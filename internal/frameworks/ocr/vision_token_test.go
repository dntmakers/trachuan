package ocr

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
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
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := json.Marshal(map[string]string{"type": "service_account", "client_email": "test@example.invalid", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})), "token_uri": "https://oauth2.googleapis.com/token"})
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
		`{"access_token":"","token_type":"Bearer","expires_in":3600}`,
		`{"access_token":"synthetic","token_type":"Basic","expires_in":3600}`,
		`{"access_token":"synthetic","token_type":"Bearer","expires_in":0}`,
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
	if err == nil || err.Error() != "vision authentication failed" || calls != 7 {
		t.Fatalf("endpoint error: calls=%d error=%v", calls, err)
	}
}
