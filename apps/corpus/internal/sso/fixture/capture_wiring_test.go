package fixture

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_RejectedHeadersWAFEvidence(t *testing.T) {
	cfg, fetch, store, gate, _, manifest := configForTest()
	fetch.responses = []transport.Response{{Sent: true, Overrun: true, RejectedHeaders: http.Header{"X-Amzn-Waf-Action": {"challenge"}, "Location": {"/Act/A"}, "Set-Cookie": {"secret-cookie"}}}}
	fetch.errs = []error{transport.ErrProtocol}
	_, repeat, stop, err := runAttempt(context.Background(), cfg, 1, "https://sso.agc.gov.sg/Act/A", ledger.RouteAct, 0, nil)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || repeat || stop != "denied" || line.Outcome != "denied" || !line.Overrun || !slices.Equal(line.WAFActions, []string{"challenge"}) || line.Headers["x-amzn-waf-action"] != "" || line.Headers["location"] != "" || strings.Contains(manifest.String(), "secret-cookie") || gate.pauses == 0 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeDenied || !store.completions[0].Overrun {
		t.Fatalf("stop=%s repeat=%v error=%v headers=%v ledger=%+v", stop, repeat, err, line.Headers, store.completions)
	}
}

func TestCapture_InterimWAFEvidence(t *testing.T) {
	for _, tc := range []struct{ value, want string }{{"challenge", "challenge"}, {"captcha", "captcha"}, {"unknown", "redacted"}, {"", "redacted"}} {
		t.Run("value-"+tc.value, func(t *testing.T) {
			cfg, fetch, store, gate, objects, manifest := configForTest()
			fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: http.Header{"Content-Type": {"text/plain"}}, InterimHeaders: []http.Header{{"X-Amzn-Waf-Action": {tc.value}, "Location": {"/Act/A"}, "Etag": {"\"interim\""}, "Set-Cookie": {"secret-cookie"}}}, Body: []byte("body")}}
			_, repeat, stop, err := runAttempt(context.Background(), cfg, 1, "https://sso.agc.gov.sg/Act/A", ledger.RouteAct, 0, nil)
			var line manifestLine
			if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if err != nil || repeat || stop != "denied" || line.Outcome != "denied" || !slices.Equal(line.WAFActions, []string{tc.want}) || line.Headers["x-amzn-waf-action"] != "" || line.Headers["location"] != "" || line.Headers["etag"] != "" || strings.Contains(manifest.String(), "secret-cookie") || gate.pauses == 0 || len(objects.bodies) != 0 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeDenied {
				t.Fatalf("stop=%s repeat=%v error=%v headers=%v ledger=%+v", stop, repeat, err, line.Headers, store.completions)
			}
		})
	}
}

func TestCapture_HeaderEvidence(t *testing.T) {
	for _, tc := range []struct {
		name          string
		header        http.Header
		location, waf string
		incomplete    bool
		lengths       int
	}{
		{"allowed location", http.Header{"Location": {"/Act/A"}, "Set-Cookie": {"secret"}}, "/Act/A", "", false, 0},
		{"duplicate location", http.Header{"Location": {"/Act/A", "/Act/B"}, "Set-Cookie": {"secret"}}, "redacted", "", true, 2},
		{"unknown waf", http.Header{"X-Amzn-Waf-Action": {"unknown"}, "Set-Cookie": {"secret"}}, "", "redacted", false, 0},
		{"known waf", http.Header{"X-Amzn-Waf-Action": {" challenge "}, "Set-Cookie": {"secret"}}, "", "challenge", false, 0},
		{"oversized", http.Header{"Etag": {"\"" + strings.Repeat("a", 3000) + "\""}, "Set-Cookie": {"secret"}}, "", "", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, _, _, _, manifest := configForTest()
			tc.header.Set("Content-Type", "text/plain")
			fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: tc.header, Body: []byte("content")}}
			_, _, _, err := runAttempt(context.Background(), cfg, 1, "https://sso.agc.gov.sg/Act/A", ledger.RouteAct, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			var line manifestLine
			if err = json.Unmarshal(manifest.Bytes(), &line); err != nil {
				t.Fatal(err)
			}
			wantWAF := []string{}
			if tc.waf != "" {
				wantWAF = append(wantWAF, tc.waf)
			}
			if line.Headers["location"] != tc.location || !slices.Equal(line.WAFActions, wantWAF) || line.Headers["x-amzn-waf-action"] != "" || line.EvidenceIncomplete != tc.incomplete || len(line.LocationLengths) != tc.lengths || strings.Contains(manifest.String(), "secret") || len(line.Headers["etag"]) > 2048 {
				t.Fatalf("evidence=%+v", line)
			}
		})
	}
}

func TestCapture_ExtrasRequireVerifiedPages(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		media, body string
		wantErr     bool
		wantStop    string
	}{
		{"missing", 404, "text/html", `<a href="/Act/A">x</a>`, true, ""},
		{"redirect", 302, "text/html", `<a href="/Act/A">x</a>`, false, "redirect"},
		{"xhtml", 200, "application/xhtml+xml", `<a href="/Act/A">x</a>`, true, ""},
		{"unverified", 200, "text/html", `<a href="/Act/A">x</a>`, false, "denied"},
		{"verified", 200, "text/html", `Singapore Statutes Online <a href="/Act/A">x</a>`, false, "denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, _, _, _ := configForTest()
			cfg.Resume = true
			cfg.Recorded = map[int]Progress{}
			for n := 1; n <= len(Candidates()); n++ {
				cfg.Recorded[n] = Progress{Done: true}
			}
			cfg.Recorded[11] = Progress{}
			cfg.Extra = []string{"https://sso.agc.gov.sg/Act/A"}
			fetch.responses = []transport.Response{{Sent: true, Status: tc.status, Header: http.Header{"Content-Type": {tc.media}}, Body: []byte(tc.body)}, {Sent: true, Status: 403}}
			result, err := Capture(context.Background(), cfg)
			if (err != nil) != tc.wantErr || result.Stopped != tc.wantStop {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			wantCalls := 1
			if tc.name == "verified" {
				wantCalls = 2
			}
			if fetch.calls != wantCalls || len(store.reservations) != wantCalls {
				t.Fatalf("calls=%d reservations=%d", fetch.calls, len(store.reservations))
			}
		})
	}
}

type wiringObjects struct {
	*fakeObjects
	data []byte
}

func (o wiringObjects) Read(_ context.Context, ref sgcache.Ref) ([]byte, error) {
	sum := sha256.Sum256(o.data)
	if ref.SHA256 != hex.EncodeToString(sum[:]) || ref.Size != int64(len(o.data)) {
		return nil, sgcache.ErrCorrupt
	}
	return o.data, nil
}

func TestCapture_ResumeRequiresVerifiedEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, outcome, media, body string
		status                     int
		route                      ledger.Route
		valid                      bool
	}{
		{"missing", "missing", "text/html", `Singapore Statutes Online <a href="/Act/A">x</a>`, 404, ledger.RouteAct, false},
		{"redirect", "redirect", "text/html", `Singapore Statutes Online <a href="/Act/A">x</a>`, 302, ledger.RouteAct, false},
		{"xhtml", "recorded", "application/xhtml+xml", `Singapore Statutes Online <a href="/Act/A">x</a>`, 200, ledger.RouteAct, false},
		{"unverified", "recorded", "text/html", `<a href="/Act/A">x</a>`, 200, ledger.RouteAct, false},
		{"fragment", "recorded", "text/html", `Singapore Statutes Online <a href="/Act/A">x</a>`, 200, ledger.RouteFragment, false},
		{"wrong status", "recorded", "text/html", `Singapore Statutes Online <a href="/Act/A">x</a>`, 404, ledger.RouteAct, false},
		{"misbound fixture", "recorded", "text/html", `Singapore Statutes Online <a href="/Act/A">x</a>`, 200, ledger.RouteAct, false},
		{"verified", "recorded", "text/html", `Singapore Statutes Online <a href="/Act/A">x</a>`, 200, ledger.RouteAct, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, _, objects, _ := configForTest()
			f, err := os.CreateTemp(t.TempDir(), "manifest")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = f.Close() })
			fixtureNumber, sourceURL := 11, Candidates()[10]
			if tc.route == ledger.RouteFragment {
				fixtureNumber, sourceURL = 14, Candidates()[13]
			}
			if tc.name == "misbound fixture" {
				fixtureNumber = 2
			}
			sum := sha256.Sum256([]byte(tc.body))
			line := manifestLine{Fixture: fixtureNumber, URL: sourceURL, Outcome: tc.outcome, Status: tc.status, Route: tc.route, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(tc.body)), Headers: map[string]string{"content-type": tc.media}, MediaType: tc.media, PauseReasons: []string{}}
			if tc.valid {
				line.Attempt = "test-f11-r0"
				line.StartedAt = "2026-01-01T00:00:00Z"
				line.Sent = true
			}
			if err = writeManifest(f, line); err != nil {
				t.Fatal(err)
			}
			cfg.Manifest = f
			cfg.Objects = wiringObjects{fakeObjects: objects, data: []byte(tc.body)}
			cfg.Resume = true
			cfg.Recorded = map[int]Progress{}
			for n := 1; n <= len(Candidates()); n++ {
				cfg.Recorded[n] = Progress{Done: true}
			}
			cfg.Extra = []string{"https://sso.agc.gov.sg/Act/A"}
			fetch.responses = []transport.Response{{Sent: true, Status: 403}}
			result, err := Capture(context.Background(), cfg)
			if tc.valid {
				if err != nil || result.Stopped != "denied" || fetch.calls != 1 || len(store.reservations) != 1 {
					t.Fatalf("result=%+v error=%v calls=%d reservations=%d", result, err, fetch.calls, len(store.reservations))
				}
			} else if err == nil || fetch.calls != 0 || len(store.reservations) != 0 {
				t.Fatalf("result=%+v error=%v calls=%d reservations=%d", result, err, fetch.calls, len(store.reservations))
			}
		})
	}
}

func TestCapture_RejectsDuplicateExtrasBeforeReservation(t *testing.T) {
	for _, extra := range [][]string{
		{Candidates()[10]},
		{"https://sso.agc.gov.sg/Act/A", "https://sso.agc.gov.sg/Act/A"},
		{"https://sso.agc.gov.sg/Act/A?token=secret"},
	} {
		cfg, fetch, store, _, _, _ := configForTest()
		cfg.Extra = extra
		fetch.responses = []transport.Response{{Sent: true, Status: 403}}
		if _, err := Capture(context.Background(), cfg); err == nil || fetch.calls != 0 || len(store.reservations) != 0 {
			t.Fatalf("error=%v calls=%d reservations=%d", err, fetch.calls, len(store.reservations))
		}
	}
}

func TestCapture_ReservationPurpose(t *testing.T) {
	expected := []struct {
		route   ledger.Route
		purpose ledger.Purpose
	}{
		{ledger.RouteRobots, ledger.PurposePolicy}, {ledger.RouteHome, ledger.PurposeDiscovery}, {ledger.RouteTerms, ledger.PurposePolicy}, {ledger.RouteFAQ, ledger.PurposePolicy},
		{ledger.RouteCatalogue, ledger.PurposeDiscovery}, {ledger.RouteCatalogue, ledger.PurposeDiscovery}, {ledger.RouteCatalogue, ledger.PurposeDiscovery}, {ledger.RouteCatalogue, ledger.PurposeDiscovery}, {ledger.RouteCatalogue, ledger.PurposeDiscovery}, {ledger.RouteCatalogue, ledger.PurposeDiscovery},
		{ledger.RouteAct, ledger.PurposeBody}, {ledger.RouteAct, ledger.PurposeBody}, {ledger.RouteAct, ledger.PurposeBody}, {ledger.RouteFragment, ledger.PurposeBody}, {ledger.RouteAct, ledger.PurposeBody}, {ledger.RouteAct, ledger.PurposeBody}, {ledger.RouteAct, ledger.PurposeBody}, {ledger.RouteSL, ledger.PurposeBody}, {ledger.RouteSL, ledger.PurposeBody}, {ledger.RouteSL, ledger.PurposeBody}, {ledger.RouteSL, ledger.PurposeBody}, {ledger.RouteSupplement, ledger.PurposeBody}, {ledger.RouteAct, ledger.PurposeBody},
	}
	for i, want := range expected {
		t.Run(Candidates()[i], func(t *testing.T) {
			cfg, fetch, store, _, _, _ := configForTest()
			fetch.responses = []transport.Response{{Sent: true, Status: 500}, {Sent: true, Status: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: []byte("ok")}}
			route, err := transport.Route(Candidates()[i])
			if err != nil {
				t.Fatal(err)
			}
			for retry := 0; retry < 2; retry++ {
				_, _, _, err = runAttempt(context.Background(), cfg, i+1, Candidates()[i], route, retry, nil)
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(store.reservations) != 2 {
				t.Fatalf("reservations=%d", len(store.reservations))
			}
			for _, r := range store.reservations {
				if r.Route != want.route || r.Purpose != want.purpose || r.Route == ledger.RouteHistory {
					t.Fatalf("reservation=%+v", r)
				}
			}
		})
	}
	if len(expected) != len(Candidates()) {
		t.Fatalf("expected=%d candidates=%d", len(expected), len(Candidates()))
	}
	cfg, fetch, store, _, _, _ := configForTest()
	cfg.Resume = true
	cfg.Recorded = map[int]Progress{}
	for n := 1; n <= len(Candidates()); n++ {
		cfg.Recorded[n] = Progress{Done: true}
	}
	cfg.Recorded[11] = Progress{}
	cfg.Extra = []string{"https://sso.agc.gov.sg/Act/A", "https://sso.agc.gov.sg/SL/NEW?DocDate=20200101"}
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: []byte(`Singapore Statutes Online <a href="/Act/A">x</a><a href="/SL/NEW?DocDate=20200101">y</a>`)}, {Sent: true, Status: 500}, {Sent: true, Status: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: []byte("ok")}, {Sent: true, Status: 500}, {Sent: true, Status: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: []byte("ok")}}
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Attempts != 5 {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	wantRoutes := []ledger.Route{ledger.RouteAct, ledger.RouteAct, ledger.RouteAct, ledger.RouteSL, ledger.RouteSL}
	if len(store.reservations) != len(wantRoutes) {
		t.Fatalf("reservations=%d", len(store.reservations))
	}
	for i, r := range store.reservations {
		if r.Route != wantRoutes[i] || r.Purpose != ledger.PurposeBody || r.Route == ledger.RouteHistory {
			t.Fatalf("reservation=%+v", r)
		}
	}
}

type interimPeer struct{ net.Conn }

func (c interimPeer) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 443}
}

func TestCapture_InterimWAFEndToEnd(t *testing.T) {
	for _, tc := range []struct{ value, want string }{{"challenge", "challenge"}, {"captcha", "captcha"}, {"unknown", "redacted"}, {"", "redacted"}} {
		t.Run("value-"+tc.value, func(t *testing.T) {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: transport.Host}, DNSNames: []string{transport.Host}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
			der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
			if err != nil {
				t.Fatal(err)
			}
			cert, err := x509.ParseCertificate(der)
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			roots.AddCert(cert)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Amzn-Waf-Action", tc.value)
				w.Header().Set("Location", "/Act/A")
				w.Header().Set("Set-Cookie", "secret-cookie")
				w.WriteHeader(http.StatusEarlyHints)
				w.Header().Del("X-Amzn-Waf-Action")
				w.Header().Del("Location")
				w.Header().Del("Set-Cookie")
				w.Header().Set("Content-Type", "text/plain")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "body")
			}))
			server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
			server.StartTLS()
			t.Cleanup(server.Close)
			client, err := transport.New(transport.Config{UserAgent: "test-bot", RootCAs: roots, Resolve: func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
			}, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
				c, e := (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
				if e != nil {
					return nil, e
				}
				return interimPeer{c}, nil
			}, Start: func(_ context.Context, f func() error) error { return f() }, BeginWrite: func(context.Context, net.Conn) (func(), error) { return func() {}, nil }})
			if err != nil {
				t.Fatal(err)
			}
			cfg, _, store, gate, objects, manifest := configForTest()
			cfg.Fetcher = client
			_, repeat, stop, err := runAttempt(context.Background(), cfg, 1, "https://sso.agc.gov.sg/Act/A", ledger.RouteAct, 0, nil)
			var line manifestLine
			if e := json.Unmarshal(manifest.Bytes(), &line); e != nil {
				t.Fatal(e)
			}
			if err != nil || repeat || stop != "denied" || line.Outcome != "denied" || !slices.Equal(line.WAFActions, []string{tc.want}) || line.Headers["x-amzn-waf-action"] != "" || line.Headers["location"] != "" || strings.Contains(manifest.String(), "secret-cookie") || gate.pauses == 0 || len(objects.bodies) != 0 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeDenied {
				t.Fatalf("stop=%s repeat=%v error=%v headers=%v ledger=%+v", stop, repeat, err, line.Headers, store.completions)
			}
		})
	}
}
