package adminportal

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

type testKeys struct{ key *rsa.PublicKey }

func (k testKeys) Key(string) (*rsa.PublicKey, error) { return k.key, nil }
func (k testKeys) Usable() bool                       { return k.key != nil }

func TestJWT_RejectsInvalidClaims(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1900000000, 0)
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{Keys: testKeys{&key.PublicKey}, Clock: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		claim string
		value any
	}{
		{"iss", "https://wrong.cloudflareaccess.com"}, {"aud", []string{"wrong"}}, {"sub", ""}, {"type", "service"}, {"email", "other@example.com"},
		{"iat", now.Add(31 * time.Second).Unix()}, {"exp", now.Add(17 * time.Minute).Unix()}, {"nbf", now.Add(31 * time.Second).Unix()},
	}
	for _, tc := range cases {
		t.Run(tc.claim+"/"+fmt.Sprint(tc.value), func(t *testing.T) {
			claims := map[string]any{"iss": "https://example.cloudflareaccess.com", "aud": []string{"aud"}, "sub": "subject", "email": "owner@example.com", "type": "app", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}
			claims[tc.claim] = tc.value
			token, err := jwt.Signed(signer).Claims(claims).Serialize()
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("GET", "https://admin.example.com/", nil)
			r.Header.Set("Cf-Access-Jwt-Assertion", token)
			if _, outcome := p.verify(r); outcome != "invalid" {
				t.Fatalf("got %s", outcome)
			}
		})
	}
	for _, tc := range []struct {
		expiry time.Time
		want   string
	}{
		{now.Add(-29 * time.Second), "accepted"},
		{now.Add(-30 * time.Second), "invalid"},
		{now.Add(-31 * time.Second), "invalid"},
	} {
		claims := map[string]any{"iss": "https://example.cloudflareaccess.com", "aud": []string{"aud"}, "sub": "subject", "email": "owner@example.com", "type": "app", "iat": now.Add(-2 * time.Minute).Unix(), "exp": tc.expiry.Unix()}
		token, err := jwt.Signed(signer).Claims(claims).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "https://admin.example.com/", nil)
		r.Header.Set("Cf-Access-Jwt-Assertion", token)
		if _, outcome := p.verify(r); outcome != tc.want {
			t.Errorf("expiry %v: got %s want %s", tc.expiry, outcome, tc.want)
		}
	}
}

func TestJWT_VerifiedIdentity(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1900000000, 0)
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{Keys: testKeys{&key.PublicKey}, Clock: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{"iss": "https://example.cloudflareaccess.com", "aud": []string{"aud"}, "sub": "subject", "email": "owner@example.com", "type": "app", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}
	token, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://admin.example.com/allowlist", nil)
	r.Header.Set("Cf-Access-Jwt-Assertion", token)
	id, outcome := p.verify(r)
	if outcome != "accepted" || id.Subject != "subject" || id.Actor != "access:example.cloudflareaccess.com/subject" {
		t.Fatalf("identity %#v outcome %s", id, outcome)
	}
	p.deps.Pages = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := IdentityFromContext(r.Context())
		if !ok || identity.Subject != "subject" {
			t.Error("verified identity missing")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("authenticated request: %d", w.Code)
	}
	if err := os.WriteFile(filepath.Join(p.config.HoldsDir, "operator-hold"), []byte("held\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	p.ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("held request: %d", w.Code)
	}
	r.Header.Add("Cf-Access-Jwt-Assertion", token)
	_, outcome = p.verify(r)
	if outcome != "invalid" {
		t.Fatalf("duplicate header: %s", outcome)
	}
}
