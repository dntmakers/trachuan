package adminportal

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

type blockingKeys struct {
	key     *rsa.PublicKey
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (k *blockingKeys) Key(string) (*rsa.PublicKey, error) {
	if k.calls.Add(1) <= 4 {
		k.entered <- struct{}{}
		<-k.release
	}
	return k.key, nil
}
func (k *blockingKeys) Usable() bool { return true }

func signedPortal(t *testing.T, pages http.Handler) (*Portal, string, *rsa.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1900000000, 0)
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{Pages: pages, Stylesheet: []byte("body{}"), Keys: testKeys{&key.PublicKey}, Clock: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwt.Signed(signer).Claims(map[string]any{"iss": "https://example.cloudflareaccess.com", "aud": []string{"aud"}, "sub": "subject", "email": "owner@example.com", "type": "app", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return p, token, &key.PublicKey
}

func TestPortal_PostBoundaries(t *testing.T) {
	p, token, _ := signedPortal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	cases := []struct {
		name, origin, media, body string
		duplicate                 bool
		want                      int
	}{
		{"valid", "https://admin.example.com", "application/x-www-form-urlencoded", "scope=x", false, 204},
		{"missing origin", "", "application/x-www-form-urlencoded", "scope=x", false, 403},
		{"foreign origin", "https://other.example.com", "application/x-www-form-urlencoded", "scope=x", false, 403},
		{"duplicate origin", "https://admin.example.com", "application/x-www-form-urlencoded", "scope=x", true, 403},
		{"wrong media", "https://admin.example.com", "text/plain", "scope=x", false, 415},
		{"oversized", "https://admin.example.com", "application/x-www-form-urlencoded", strings.Repeat("x", 65537), false, 413},
		{"boundary", "https://admin.example.com", "application/x-www-form-urlencoded", strings.Repeat("x", 65536), false, 204},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "https://admin.example.com/allowlist/allow", strings.NewReader(tc.body))
			r.Header.Set("Cf-Access-Jwt-Assertion", token)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.duplicate {
				r.Header.Add("Origin", tc.origin)
			}
			r.Header.Set("Content-Type", tc.media)
			w := httptest.NewRecorder()
			p.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestPortal_AdmissionBeforeVerification(t *testing.T) {
	p, token, key := signedPortal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	keys := &blockingKeys{key: key, entered: make(chan struct{}, 4), release: make(chan struct{})}
	p.deps.Keys = keys
	done := make(chan int, 4)
	for i := 0; i < 4; i++ {
		go func() {
			r := httptest.NewRequest(http.MethodPost, "https://admin.example.com/allowlist/allow", strings.NewReader("scope=x"))
			r.Header.Set("Cf-Access-Jwt-Assertion", token)
			r.Header.Set("Origin", "https://admin.example.com")
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			p.ServeHTTP(w, r)
			done <- w.Code
		}()
	}
	for i := 0; i < 4; i++ {
		<-keys.entered
	}
	fifth := httptest.NewRequest(http.MethodPost, "https://admin.example.com/allowlist/allow", strings.NewReader("scope=x"))
	fifth.Header.Set("Cf-Access-Jwt-Assertion", token)
	fifth.Header.Set("Origin", "https://admin.example.com")
	fifth.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	p.ServeHTTP(w, fifth)
	css := httptest.NewRecorder()
	p.ServeHTTP(css, httptest.NewRequest(http.MethodGet, "https://admin.example.com/static/admin.css", nil))
	close(keys.release)
	for i := 0; i < 4; i++ {
		if code := <-done; code != 204 {
			t.Errorf("admitted request: %d", code)
		}
	}
	if w.Code != 503 || keys.calls.Load() != 4 {
		t.Errorf("fifth status %d, key calls %d", w.Code, keys.calls.Load())
	}
	if css.Code != 200 {
		t.Errorf("stylesheet status %d", css.Code)
	}
}

func TestPortal_ServerTimeouts(t *testing.T) {
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{})
	if err != nil {
		t.Fatal(err)
	}
	s := p.Server()
	if s.ReadHeaderTimeout != 5*time.Second || s.ReadTimeout != 10*time.Second || s.WriteTimeout != 30*time.Second || s.IdleTimeout != 120*time.Second || s.MaxHeaderBytes != 16<<10 {
		t.Fatalf("unexpected server limits: %+v", s)
	}
}

func TestFixedError_LocalLink(t *testing.T) {
	w := httptest.NewRecorder()
	fixedError(w, http.StatusForbidden)
	if !strings.Contains(w.Body.String(), `href="/allowlist"`) {
		t.Fatalf("missing fixed link: %s", w.Body.String())
	}
}

func TestPortal_HostAndStylesheet(t *testing.T) {
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{Stylesheet: []byte("body{}")})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, path string
		status     int
	}{
		{"wrong.example.com", "/static/admin.css", 403},
		{"admin.example.com", "/static/admin.css", 200},
		{"admin.example.com", "/allowlist", 403},
	} {
		r := httptest.NewRequest(http.MethodGet, "https://"+tc.host+tc.path, nil)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s %s: got %d want %d", tc.host, tc.path, w.Code, tc.status)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing security headers")
		}
	}
}
