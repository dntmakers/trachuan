package adminjwks

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

func TestCache_RotationAndStaleness(t *testing.T) {
	key, keyErr := rsa.GenerateKey(rand.Reader, 2048)
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	var mu sync.Mutex
	body := jwksBody(t, "first", &key.PublicKey)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if _, writeErr := w.Write([]byte(body)); writeErr != nil {
			t.Error(writeErr)
		}
	}))
	defer server.Close()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := newCacheForTest(server.URL, server.Client(), func() time.Time { return now })
	if c.Usable() {
		t.Fatal("empty cache usable")
	}
	if err := c.refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Key("first"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	body = jwksBody(t, "second", &key.PublicKey)
	mu.Unlock()
	if _, err := c.Key("second"); err == nil {
		t.Fatal("unknown key accepted")
	}
	mu.Lock()
	got := calls
	mu.Unlock()
	if got != 1 {
		t.Fatalf("throttle calls = %d", got)
	}
	now = now.Add(30 * time.Second)
	if err := c.refreshUnknown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Key("second"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Key("first"); err == nil {
		t.Fatal("old key retained")
	}
	mu.Lock()
	body = "bad"
	mu.Unlock()
	now = now.Add(30 * time.Second)
	if err := c.refreshUnknown(context.Background()); err == nil {
		t.Fatal("malformed accepted")
	}
	if _, err := c.Key("second"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(15 * time.Minute)
	if c.Usable() {
		t.Fatal("stale cache usable")
	}
	if _, err := c.Key("second"); err == nil {
		t.Fatal("stale key accepted")
	}
	restarted := newCacheForTest(server.URL, server.Client(), func() time.Time { return now })
	if restarted.Usable() {
		t.Fatal("restart retained keys")
	}
}

func TestCache_InvalidRSAKeepsLastGoodSet(t *testing.T) {
	key, keyErr := rsa.GenerateKey(rand.Reader, 2048)
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	body := jwksBody(t, "good", &key.PublicKey)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, writeErr := w.Write([]byte(body)); writeErr != nil {
			t.Error(writeErr)
		}
	}))
	defer server.Close()
	now := time.Now()
	c := newCacheForTest(server.URL, server.Client(), func() time.Time { return now })
	err := c.refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"keys":[{"kty":"RSA","kid":"bad","n":"AA","e":"AQAB"}]}`,
		`{"keys":[{"kty":"RSA","kid":"bad","n":"AQ","e":"AQAB"}]}`,
		jwksBody(t, "bad", &rsa.PublicKey{N: key.N, E: 2}),
		jwksBody(t, "bad", &rsa.PublicKey{N: key.N, E: 1}),
	} {
		body = bad
		now = now.Add(30 * time.Second)
		if err = c.refresh(context.Background()); err == nil {
			t.Fatal("invalid RSA key accepted")
		}
		if c.LastError() == nil {
			t.Fatal("refresh failure not recorded")
		}
		if _, err = c.Key("good"); err != nil {
			t.Fatal(err)
		}
	}
	body = jwksBody(t, "good", &key.PublicKey)
	now = now.Add(30 * time.Second)
	if err = c.refresh(context.Background()); err != nil || c.LastError() != nil {
		t.Fatalf("successful refresh did not clear error: %v", err)
	}
}

func TestCache_RejectsBadSets(t *testing.T) {
	key, keyErr := rsa.GenerateKey(rand.Reader, 2048)
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	one := jwksBody(t, "same", &key.PublicKey)
	var obj struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal([]byte(one), &obj); err != nil {
		t.Fatal(err)
	}
	duplicate := `{"keys":[` + string(obj.Keys[0]) + `,` + string(obj.Keys[0]) + `]}`
	for _, body := range []string{"{}", `{"keys":[]}`, "garbage", duplicate, strings.Repeat("x", 65537), one + " {}"} {
		t.Run(body[:min(len(body), 16)], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, writeErr := w.Write([]byte(body)); writeErr != nil {
					t.Error(writeErr)
				}
			}))
			defer server.Close()
			c := newCacheForTest(server.URL, server.Client(), time.Now)
			if err := c.refresh(context.Background()); err == nil {
				t.Fatal("bad set accepted")
			}
		})
	}
}

func jwksBody(t *testing.T, kid string, key *rsa.PublicKey) string {
	t.Helper()
	data, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key, KeyID: kid, Algorithm: "RS256", Use: "sig"}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
