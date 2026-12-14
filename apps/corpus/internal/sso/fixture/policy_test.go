package fixture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type policyOrderObjects struct {
	*fakeObjects
	gate *fakeGate
}

func (o policyOrderObjects) Put(ctx context.Context, body []byte) (sgcache.Ref, error) {
	if o.gate.pauses == 0 {
		return sgcache.Ref{}, errors.New("policy pause was not set before storage")
	}
	return o.fakeObjects.Put(ctx, body)
}

func policyResponse(status int, media, body string) transport.Response {
	return transport.Response{Sent: true, Status: status, Header: map[string][]string{"Content-Type": {media}}, Body: []byte(body)}
}

type policySyncWriter struct {
	bytes.Buffer
	calls, failAt int
	err           error
}

func (w *policySyncWriter) Sync() error {
	w.calls++
	if w.calls == w.failAt {
		return w.err
	}
	return nil
}

type policyObjectReader struct{ calls int }

func (r *policyObjectReader) Read(context.Context, sgcache.Ref) ([]byte, error) {
	r.calls++
	return []byte("content"), nil
}

func TestCapture_PolicyHTML200(t *testing.T) {
	robots := policyResponse(404, "text/plain", "not found")
	home := policyResponse(200, "text/plain", "home")
	html := policyResponse(200, "text/html", "Singapore Statutes Online <p>terms</p>")
	for _, tc := range []struct {
		name       string
		responses  []transport.Response
		calls      int
		outcome    string
		completion ledger.Outcome
		objects    int
	}{
		{"robots-200", []transport.Response{html, policyResponse(403, "text/plain", "")}, 1, "recorded", ledger.OutcomeSuccess, 1},
		{"terms-plain", []transport.Response{robots, home, policyResponse(200, "text/plain", "terms"), policyResponse(403, "text/plain", "")}, 3, "unsupported_media", ledger.OutcomeSuccess, 2},
		{"faq-plain", []transport.Response{robots, home, html, policyResponse(200, "text/plain", "faq"), policyResponse(403, "text/plain", "")}, 4, "unsupported_media", ledger.OutcomeSuccess, 3},
		{"terms-redirect", []transport.Response{robots, home, policyResponse(302, "text/plain", ""), policyResponse(403, "text/plain", "")}, 3, "redirect", ledger.OutcomeFailure, 2},
		{"terms-server-error", []transport.Response{robots, home, policyResponse(503, "text/plain", ""), policyResponse(403, "text/plain", "")}, 3, "failed", ledger.OutcomeFailure, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, gate, objects, manifest := configForTest()
			if tc.name == "robots-200" {
				cfg.Objects = policyOrderObjects{fakeObjects: objects, gate: gate}
			}
			fetch.responses = tc.responses
			result, err := Capture(context.Background(), cfg)
			if err != nil || result.Stopped != tc.outcome || fetch.calls != tc.calls || gate.pauses == 0 {
				t.Fatalf("result %+v err %v calls %d pauses %d", result, err, fetch.calls, gate.pauses)
			}
			if len(store.completions) != tc.calls || store.completions[tc.calls-1].Outcome != tc.completion || !store.completions[tc.calls-1].Paused || len(objects.bodies) != tc.objects {
				t.Fatalf("completions %+v objects %d", store.completions, len(objects.bodies))
			}
			dec := json.NewDecoder(manifest)
			var last manifestLine
			for i := 0; i < tc.calls; i++ {
				if err := dec.Decode(&last); err != nil {
					t.Fatal(err)
				}
			}
			if last.Outcome != tc.outcome {
				t.Fatalf("manifest outcome %s", last.Outcome)
			}
		})
	}
	t.Run("reviewed-404-and-html-with-distinct-browser-hash", func(t *testing.T) {
		cfg, fetch, _, _, objects, _ := configForTest()
		browserHash := strings.Repeat("f", 64)
		observedHash := sha256.Sum256(html.Body)
		if browserHash == hex.EncodeToString(observedHash[:]) {
			t.Fatal("hash fixture must differ")
		}
		base := cfg.Permission
		cfg.Permission = func() (Permission, error) { p, err := base(); p.TermsSHA256 = browserHash; return p, err }
		fetch.responses = []transport.Response{robots, home, html, html, policyResponse(403, "text/plain", "")}
		result, err := Capture(context.Background(), cfg)
		if err != nil || result.Stopped != "denied" || result.Recorded != 4 || fetch.calls != 5 || len(objects.bodies) != 4 {
			t.Fatalf("result %+v error %v calls %d objects %d", result, err, fetch.calls, len(objects.bodies))
		}
	})
	t.Run("stale-permission", func(t *testing.T) {
		cfg, fetch, store, _, _, _ := configForTest()
		base := cfg.Permission
		cfg.Permission = func() (Permission, error) { p, err := base(); p.Reviewed = "2000-01-01"; return p, err }
		result, err := Capture(context.Background(), cfg)
		if err != nil || result.Stopped != "permission" || fetch.calls != 0 || len(store.reservations) != 0 {
			t.Fatalf("result %+v error %v calls %d", result, err, fetch.calls)
		}
	})
	t.Run("failed-policy-sync", func(t *testing.T) {
		cfg, fetch, store, gate, _, _ := configForTest()
		failure := errors.New("policy sync failed")
		manifest := &policySyncWriter{failAt: 3, err: failure}
		cfg.Manifest = manifest
		fetch.responses = []transport.Response{robots, home, html, html}
		_, err := Capture(context.Background(), cfg)
		if !errors.Is(err, failure) || fetch.calls != 3 || gate.pauses == 0 || len(store.completions) != 3 {
			t.Fatalf("error %v calls %d pauses %d completions %d", err, fetch.calls, gate.pauses, len(store.completions))
		}
	})
}

func TestCapture_RejectXHTML(t *testing.T) {
	cfg, fetch, store, gate, objects, manifest := configForTest()
	fetch.responses = []transport.Response{policyResponse(200, "application/xhtml+xml", "Singapore Statutes Online")}
	links := make(map[string]bool)
	_, repeat, stop, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, links)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || repeat || stop != "" || line.Outcome != "unsupported_media" || len(objects.bodies) != 0 || len(links) != 0 || gate.pauses != 0 || store.completions[0].Outcome != ledger.OutcomeSuccess {
		t.Fatalf("outcome %s stop %s error %v pauses %d", line.Outcome, stop, err, gate.pauses)
	}
	t.Run("ordinary-capture-continues", func(t *testing.T) {
		cfg, fetch, _, _, objects, _ := configForTest()
		skipToAct(&cfg)
		fetch.responses = []transport.Response{policyResponse(200, "application/xhtml+xml", "Singapore Statutes Online <a href=\"/Act/OTHER\">x</a>"), policyResponse(403, "text/plain", "")}
		result, err := Capture(context.Background(), cfg)
		if err != nil || result.Stopped != "denied" || fetch.calls != 2 || len(objects.bodies) != 0 {
			t.Fatalf("result %+v error %v calls %d objects %d", result, err, fetch.calls, len(objects.bodies))
		}
	})
	t.Run("retained-xhtml-on-resume", func(t *testing.T) {
		f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		r := ledger.Reservation{ID: "test-f11-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: at, MaxBytes: 2 * limit}
		status := int32(200)
		completion := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeSuccess}
		snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: r.Scope, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r, Completion: &completion}}}
		line := manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: r.ID, Route: r.Route, StartedAt: at.Format(time.RFC3339), Sent: true, Status: 200, Outcome: "recorded", Headers: map[string]string{"content-type": "application/xhtml+xml"}, MediaType: "application/xhtml+xml", PauseReasons: []string{}, SHA256: strings.Repeat("a", 64), Size: 7}
		if err = writeManifest(f, line); err != nil {
			t.Fatal(err)
		}
		reader := &policyObjectReader{}
		if _, err = ReconcileCapture(context.Background(), f, "test", nil, snapshot, reader); err == nil || reader.calls != 0 {
			t.Fatalf("error %v reads %d", err, reader.calls)
		}
	})
	t.Run("robots-404-xhtml", func(t *testing.T) {
		cfg, fetch, store, gate, objects, _ := configForTest()
		fetch.responses = []transport.Response{policyResponse(404, "application/xhtml+xml", "not found"), policyResponse(403, "text/plain", "")}
		result, err := Capture(context.Background(), cfg)
		if err != nil || result.Stopped != "unsupported_media" || fetch.calls != 1 || gate.pauses == 0 || len(objects.bodies) != 0 || !store.completions[0].Paused {
			t.Fatalf("result %+v error %v calls %d", result, err, fetch.calls)
		}
	})
	for _, route := range []int{1, 3, 4} {
		t.Run(string(rune('0'+route)), func(t *testing.T) {
			cfg, fetch, store, gate, objects, _ := configForTest()
			robots := policyResponse(404, "text/plain", "not found")
			home := policyResponse(200, "text/plain", "home")
			html := policyResponse(200, "text/html", "Singapore Statutes Online")
			all := []transport.Response{robots, home, html, html}
			all[route-1] = policyResponse(200, "application/xhtml+xml", "Singapore Statutes Online")
			fetch.responses = append(all, policyResponse(403, "text/plain", ""))
			result, err := Capture(context.Background(), cfg)
			if err != nil || result.Stopped != "unsupported_media" || fetch.calls != route || gate.pauses == 0 || !store.completions[route-1].Paused {
				t.Fatalf("route %d result %+v err %v calls %d pauses %d objects %d", route, result, err, fetch.calls, gate.pauses, len(objects.bodies))
			}
		})
	}
}
