package ocr

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestGoogleToken_AuditsBeforeNetwork(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := json.Marshal(map[string]string{"type": "service_account", "client_email": "test@example.invalid", "audience": "https://other.invalid", "private_key_id": "test-key", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})), "token_uri": "https://oauth2.googleapis.com/token"})
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	for _, dir := range []string{managed, work} {
		if mkdirErr := os.Mkdir(dir, 0700); mkdirErr != nil {
			t.Fatal(mkdirErr)
		}
	}
	if initErr := initializeLedger(managed, work, time.Now()); initErr != nil {
		t.Fatal(initErr)
	}
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	ctx := withLedgerScope(context.Background(), l, cap, "")
	calls := 0
	status, body := http.StatusOK, `{"access_token":"synthetic","token_type":"Bearer","expires_in":3600}`
	client := func() *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if parseErr := r.ParseForm(); parseErr != nil {
				t.Error(parseErr)
			}
			if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Error("invalid OAuth token request")
			}
			parts := strings.Split(r.Form.Get("assertion"), ".")
			if len(parts) != 3 {
				t.Fatal("invalid JWT assertion")
			}
			header, headerErr := base64.RawURLEncoding.DecodeString(parts[0])
			var headers map[string]any
			if headerErr != nil || json.Unmarshal(header, &headers) != nil || headers["alg"] != "RS256" || headers["typ"] != "JWT" || headers["kid"] != "test-key" {
				t.Errorf("invalid JWT header: %s", header)
			}
			signature, signatureErr := base64.RawURLEncoding.DecodeString(parts[2])
			digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			if signatureErr != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature) != nil {
				t.Error("invalid JWT signature")
			}
			payload, decodeErr := base64.RawURLEncoding.DecodeString(parts[1])
			var claims map[string]any
			if decodeErr != nil || json.Unmarshal(payload, &claims) != nil || claims["aud"] != "https://oauth2.googleapis.com/token" || claims["iss"] != "test@example.invalid" || claims["scope"] != "https://www.googleapis.com/auth/cloud-vision" {
				t.Errorf("invalid JWT claims: %s", payload)
			}
			issued, issuedOK := claims["iat"].(float64)
			expiry, expiryOK := claims["exp"].(float64)
			if !issuedOK || !expiryOK || expiry-issued != 3600 || int64(issued) < time.Now().Unix()-60 || int64(issued) > time.Now().Unix()+60 {
				t.Errorf("invalid JWT times: %s", payload)
			}
			record := l.records[len(l.records)-1]
			if record.Kind != "send" || record.Operation != "oauth" {
				t.Error("OAuth send not recorded before network")
			}
			checkpoint, checkpointErr := readCheckpoint(managed)
			if checkpointErr != nil || checkpoint.Sequence != uint64(len(l.records)-1) {
				t.Error("OAuth send checkpoint not synced before network")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})}
	}
	before := len(l.records)
	token, err := googleTokenWithClient(ctx, creds, client())
	if err != nil || token != "synthetic" || calls != 1 || len(l.records) != before+1 {
		t.Fatalf("token=%q calls=%d records=%d error=%v", token, calls, len(l.records)-before, err)
	}
	_, err = googleTokenWithClient(context.Background(), creds, client())
	if err == nil || calls != 1 {
		t.Fatalf("missing recorder: calls=%d error=%v", calls, err)
	}
	idToken := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`)) + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":4102444800}`)) + ".signature"
	for _, invalid := range []string{
		`{"access_token":"synthetic","access_token":"synthetic","token_type":"Bearer","expires_in":3600}`,
		`{"access_token":"","token_type":"Bearer","expires_in":3600}`,
		`{"access_token":"synthetic","token_type":"Basic","expires_in":3600}`,
		`{"access_token":"synthetic","token_type":"Bearer","expires_in":0}`,
		`{"access_token":"synthetic","token_type":"Bearer","expires_in":-1}`,
		`{"access_token":"synthetic","token_type":"Bearer","expires_in":9223372037}`,
		`{"access_token":"synthetic","token_type":"Bearer","expires_in":3600,"expires_in":3600}`,
		`{"access_token":"synthetic","token_type":"Bearer"}`,
		`{"access_token":"synthetic","token_type":"Bearer","id_token":"` + idToken + `"}`,
	} {
		body = invalid
		if _, invalidErr := googleTokenWithClient(ctx, creds, client()); invalidErr == nil {
			t.Errorf("accepted invalid token response: %s", invalid)
		}
	}
	status, body = http.StatusBadRequest, `{"error":"invalid_grant"}`
	_, err = googleTokenWithClient(ctx, creds, client())
	if err == nil || err.Error() != "vision authentication failed" || calls != 11 {
		t.Fatalf("endpoint error: calls=%d error=%v", calls, err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	var account map[string]string
	if err = json.Unmarshal(creds, &account); err != nil {
		t.Fatal(err)
	}
	account["private_key"] = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}))
	creds, err = json.Marshal(account)
	if err != nil {
		t.Fatal(err)
	}
	status, body = http.StatusOK, `{"access_token":"synthetic","token_type":"Bearer","expires_in":3600}`
	if token, tokenErr := googleTokenWithClient(ctx, creds, client()); tokenErr != nil || token != "synthetic" {
		t.Fatalf("PKCS#8 token=%q error=%v", token, tokenErr)
	}
	reused := client()
	before = len(l.records)
	for i := 0; i < 2; i++ {
		if _, tokenErr := googleTokenWithClient(ctx, creds, reused); tokenErr != nil {
			t.Fatal(tokenErr)
		}
		if len(l.records) != before+i+1 {
			t.Errorf("exchange %d wrote %d records", i+1, len(l.records)-before)
		}
	}
}

func TestGoogleToken_ExpiryUsesExpiresIn(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	token, err := parseGoogleToken([]byte(`{"access_token":"synthetic","token_type":"bearer","expires_in":60,"id_token":"eyJhbGciOiJSUzI1NiJ9.eyJleHAiOjQxMDI0NDQ4MDB9.signature"}`), now)
	if err != nil || token.value != "synthetic" || !token.expiry.Equal(now.Add(time.Minute)) {
		t.Fatalf("token=%+v error=%v", token, err)
	}
}

func TestGoogleToken_BearerSyntax(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{"abcXYZ019-._~+/==", true},
		{"a", true},
		{strings.Repeat("a", 8192), true},
		{"", false},
		{"   ", false},
		{"a b", false},
		{"a,b", false},
		{"a=b", false},
		{"=", false},
		{"a\nb", false},
		{strings.Repeat("a", 8193), false},
	} {
		body, err := json.Marshal(map[string]any{"access_token": tc.value, "token_type": "Bearer", "expires_in": 3600})
		if err != nil {
			t.Fatal(err)
		}
		_, err = parseGoogleToken(body, time.Now())
		if (err == nil) != tc.valid {
			t.Errorf("token length %d valid=%v error=%v", len(tc.value), tc.valid, err)
		}
	}
}
