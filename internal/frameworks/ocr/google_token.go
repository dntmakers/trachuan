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
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const googleTokenURL = "https://oauth2.googleapis.com/token"
const googleVisionScope = "https://www.googleapis.com/auth/cloud-vision"

type googleAccessToken struct {
	value  string
	expiry time.Time
}

func googleToken(ctx context.Context, creds []byte) (string, error) {
	return googleTokenWithClient(ctx, creds, directClient(30*time.Second))
}

func googleTokenWithClient(ctx context.Context, creds []byte, client *http.Client) (string, error) {
	var account struct {
		Type         string `json:"type"`
		TokenURI     string `json:"token_uri"`
		Email        string `json:"client_email"`
		PrivateKey   string `json:"private_key"`
		PrivateKeyID string `json:"private_key_id"`
	}
	if json.Unmarshal(creds, &account) != nil || account.TokenURI != googleTokenURL {
		return "", errors.New("invalid Google token endpoint")
	}
	if account.Type != "service_account" || account.Email == "" {
		return "", errors.New("invalid Google credentials")
	}
	block, rest := pem.Decode([]byte(account.PrivateKey))
	if block == nil || len(strings.TrimSpace(string(rest))) != 0 {
		return "", errors.New("invalid Google credentials")
	}
	var key *rsa.PrivateKey
	switch block.Type {
	case "RSA PRIVATE KEY":
		key, _ = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "PRIVATE KEY":
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err == nil {
			key, _ = parsed.(*rsa.PrivateKey)
		}
	}
	if key == nil || key.Validate() != nil {
		return "", errors.New("invalid Google credentials")
	}
	now := time.Now()
	header, err := json.Marshal(struct {
		Algorithm string `json:"alg"`
		Type      string `json:"typ"`
		KeyID     string `json:"kid,omitempty"`
	}{"RS256", "JWT", account.PrivateKeyID})
	if err != nil {
		return "", errors.New("vision authentication failed")
	}
	claims, err := json.Marshal(struct {
		Issuer   string `json:"iss"`
		Scope    string `json:"scope"`
		Audience string `json:"aud"`
		Issued   int64  `json:"iat"`
		Expiry   int64  `json:"exp"`
	}{account.Email, googleVisionScope, googleTokenURL, now.Unix(), now.Add(time.Hour).Unix()})
	if err != nil {
		return "", errors.New("vision authentication failed")
	}
	encode := base64.RawURLEncoding.EncodeToString
	signed := encode(header) + "." + encode(claims)
	digest := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", errors.New("vision authentication failed")
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {signed + "." + encode(signature)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("vision authentication failed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	auditedClient := *client
	auditedClient.Transport = oauthAuditTransport{base: client.Transport, clock: time.Now}
	resp, err := auditedClient.Do(req)
	if err != nil {
		return "", errors.New("vision authentication failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", errors.New("vision authentication failed")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return "", errors.New("vision authentication failed")
	}
	token, err := parseGoogleToken(body, time.Now())
	if err != nil {
		return "", errors.New("vision authentication failed")
	}
	return token.value, nil
}

func parseGoogleToken(body []byte, now time.Time) (googleAccessToken, error) {
	invalid := errors.New("invalid OAuth token response")
	tree, err := parseProviderJSON(body, countProvider)
	if err != nil || !tree.valid || tree.kind != 'o' {
		return googleAccessToken{}, invalid
	}
	access, err := tree.field("access_token")
	if err != nil {
		return googleAccessToken{}, invalid
	}
	value, err := access.text()
	if err != nil || !validBearerToken(value) {
		return googleAccessToken{}, invalid
	}
	kind, err := tree.field("token_type")
	if err != nil {
		return googleAccessToken{}, invalid
	}
	tokenType, err := kind.text()
	if err != nil || !strings.EqualFold(tokenType, "Bearer") {
		return googleAccessToken{}, invalid
	}
	expires, err := tree.field("expires_in")
	if err != nil {
		return googleAccessToken{}, invalid
	}
	seconds, err := expires.integer()
	if err != nil || seconds <= 0 || seconds > int64((1<<63-1)/int64(time.Second)) {
		return googleAccessToken{}, invalid
	}
	return googleAccessToken{value: value, expiry: now.Add(time.Duration(seconds) * time.Second)}, nil
}

func validBearerToken(token string) bool {
	if len(token) == 0 || len(token) > 8192 {
		return false
	}
	padding := false
	for i := 0; i < len(token); i++ {
		ch := token[i]
		if ch == '=' {
			if i == 0 {
				return false
			}
			padding = true
			continue
		}
		if padding {
			return false
		}
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9', strings.ContainsRune("-._~+/", rune(ch)):
		default:
			return false
		}
	}
	return true
}
