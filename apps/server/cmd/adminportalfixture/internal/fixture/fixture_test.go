package fixture

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfig_RejectsNonLoopback(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", "localhost:80", "192.0.2.1:80", "[::]:0", "127.0.0.1:", "127.0.0.1:65536"} {
		if err := validateListen(addr); err == nil {
			t.Errorf("accepted %q", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		if err := validateListen(addr); err != nil {
			t.Errorf("rejected %q: %v", addr, err)
		}
	}
}

func TestConfig_RequiresPrivateStateDirectory(t *testing.T) {
	var out bytes.Buffer
	cfg := Config{Listen: "127.0.0.1:0", Control: "127.0.0.1:0"}
	if err := Run(context.Background(), cfg, &out); err == nil {
		t.Fatal("accepted a missing state directory")
	}
}

func TestReadyLine_JSON(t *testing.T) {
	var out bytes.Buffer
	if err := readyLine(&out, "127.0.0.1:1234", "127.0.0.1:5678"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{\"url\":\"http://127.0.0.1:1234\",\"control\":\"http://127.0.0.1:5678\"}\n" {
		t.Fatalf("unexpected line %q", out.String())
	}
}

func TestControl_RejectsUnknownValues(t *testing.T) {
	k, err := newKeys()
	if err != nil {
		t.Fatal(err)
	}
	state := newControls(k, &fakeBackend{})
	state.holds = t.TempDir()
	for _, tc := range []struct{ path, body string }{
		{"/assertion", `{"mode":"other"}`}, {"/keys", `{"action":"other"}`}, {"/holds", `{"state":"other"}`},
		{"/seed", `{"unexpected":true}`}, {"/reset", `{"unexpected":true}`},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		state.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s returned %d", tc.path, w.Code)
		}
	}
}

type fakeBackend struct {
	entries []entry
	resets  int
}

func (b *fakeBackend) seed(_ context.Context, entries []entry) error {
	b.entries = append(b.entries, entries...)
	return nil
}
func (b *fakeBackend) reset(context.Context) error { b.entries = nil; b.resets++; return nil }

func TestControl_ValidActions(t *testing.T) {
	k, err := newKeys()
	if err != nil {
		t.Fatal(err)
	}
	b := &fakeBackend{}
	c := newControls(k, b)
	c.holds = t.TempDir()
	jwks := httptest.NewRecorder()
	c.ServeHTTP(jwks, httptest.NewRequest(http.MethodGet, "/cdn-cgi/access/certs", nil))
	if jwks.Code != http.StatusOK || !strings.Contains(jwks.Body.String(), `"kid":"fixture"`) {
		t.Fatal("fixture JWKS unavailable")
	}
	for _, tc := range []struct{ path, body string }{
		{"/assertion", `{"mode":"missing"}`}, {"/assertion", `{"mode":"invalid"}`}, {"/assertion", `{"mode":"unknown_kid"}`}, {"/assertion", `{"mode":"expired"}`}, {"/assertion", `{"mode":"valid"}`},
		{"/keys", `{"action":"unavailable"}`}, {"/keys", `{"action":"available"}`}, {"/keys", `{"action":"rotate"}`},
		{"/holds", `{"state":"held"}`}, {"/holds", `{"state":"clear"}`},
		{"/seed", `{"entries":[{"email":"owner@example.com","scope":"fixture"}]}`}, {"/reset", `{}`},
	} {
		w := httptest.NewRecorder()
		c.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
		if w.Code != 204 {
			t.Errorf("%s %s: %d", tc.path, tc.body, w.Code)
		}
	}
	if b.resets != 1 || len(b.entries) != 0 {
		t.Fatalf("reset did not clear fixture: %+v", b)
	}
}

func TestBridge(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "a.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Origin", r.Header.Get("Origin"))
		w.Header().Set("X-Host", r.Host)
		if r.Header.Get("Cf-Access-Jwt-Assertion") == "" {
			w.WriteHeader(403)
			return
		}
		w.WriteHeader(204)
	})}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	k, err := newKeys()
	if err != nil {
		t.Fatal(err)
	}
	handler := bridge(socket, "http://127.0.0.1:1234", k)
	for _, tc := range []struct{ input, want string }{{"http://127.0.0.1:1234", "https://admin.example.com"}, {"https://foreign.example.com", "https://foreign.example.com"}, {"", ""}} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/allowlist/allow", nil)
		if tc.input != "" {
			r.Header.Set("Origin", tc.input)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 204 || w.Header().Get("X-Origin") != tc.want || w.Header().Get("X-Host") != "admin.example.com" {
			t.Fatalf("origin %q: status=%d headers=%v", tc.input, w.Code, w.Header())
		}
	}
}
