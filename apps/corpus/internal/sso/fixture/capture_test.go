package fixture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type fakeGate struct {
	pauses  int
	failure error
	before  error
}

func (g *fakeGate) Track() (func(), error) { return func() {}, nil }
func (g *fakeGate) Pause() error           { g.pauses++; return nil }
func (g *fakeGate) Do(ctx context.Context, p func(context.Context) error, r func(context.Context, time.Time) error, f func(context.Context) (admission.Outcome, error)) error {
	if g.before != nil {
		return g.before
	}
	if err := p(ctx); err != nil {
		return err
	}
	if err := r(ctx, time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)); err != nil {
		return err
	}
	o, err := f(ctx)
	if o.Challenge || o.Status == 401 || o.Status == 403 || o.Status == 429 {
		g.pauses++
		return errors.Join(admission.ErrPaused, err, g.failure)
	}
	return err
}

type fakeLedger struct {
	reservations []ledger.Reservation
	completions  []ledger.Completion
	duplicate    bool
}

func (s *fakeLedger) Reserve(_ context.Context, r ledger.Reservation) (bool, error) {
	if s.duplicate {
		return false, nil
	}
	if len(s.reservations) >= 30 {
		return false, ledger.ErrBudget
	}
	s.reservations = append(s.reservations, r)
	return true, nil
}
func (s *fakeLedger) Finish(_ context.Context, _ string, c ledger.Completion) error {
	s.completions = append(s.completions, c)
	return nil
}

type fakeFetcher struct {
	responses []transport.Response
	errs      []error
	calls     int
}

func (f *fakeFetcher) Fetch(_ context.Context, _ transport.Request) (transport.Response, error) {
	i := f.calls
	f.calls++
	if i >= len(f.responses) {
		return transport.Response{}, errors.New("no response")
	}
	var err error
	if i < len(f.errs) {
		err = f.errs[i]
	}
	return f.responses[i], err
}

type fakeObjects struct {
	bodies  [][]byte
	failure error
}

func (o *fakeObjects) Put(_ context.Context, b []byte) (sgcache.Ref, error) {
	if o.failure != nil {
		return sgcache.Ref{}, o.failure
	}
	o.bodies = append(o.bodies, bytes.Clone(b))
	sum := sha256.Sum256(b)
	return sgcache.Ref{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(b))}, nil
}
func configForTest() (Config, *fakeFetcher, *fakeLedger, *fakeGate, *fakeObjects, *bytes.Buffer) {
	fetch := &fakeFetcher{}
	store := &fakeLedger{}
	gate := &fakeGate{}
	objects := &fakeObjects{}
	manifest := &bytes.Buffer{}
	cfg := Config{ID: "test", ClockSynced: true, Permission: func() (Permission, error) {
		return Permission{Source: "https://sso.agc.gov.sg/Terms-of-Use", Reviewed: "2026-12-13", TermsSHA256: strings.Repeat("a", 64), Uses: []string{"fixtures"}}, nil
	}, Now: func() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) }, Gate: gate, Store: store, Fetcher: fetch, Objects: objects, Manifest: manifest, Session: "test-session"}
	return cfg, fetch, store, gate, objects, manifest
}
func skipToAct(cfg *Config) {
	cfg.Resume = true
	cfg.Recorded = make(map[int]Progress)
	for i := 1; i <= 10; i++ {
		cfg.Recorded[i] = Progress{Done: true, Attempts: 1}
	}
}

func TestCapture_ChallengeMedia(t *testing.T) {
	for _, tc := range []struct {
		name, media, body string
		recorded, stored  int
		stop              string
	}{
		{"plain robots", "text/plain; charset=utf-8", "User-agent: *", 1, 1, "denied"},
		{"HTML challenge", "text/html; charset=utf-8", "challenge", 0, 0, "denied"},
		{"XHTML challenge", "application/xhtml+xml", "challenge", 0, 0, "denied"},
		{"missing type", "", "challenge", 0, 0, "denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, _, _, objects, _ := configForTest()
			skipToAct(&cfg)
			fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {tc.media}}, Body: []byte(tc.body)}, {Sent: true, Status: 403}}
			result, err := Capture(context.Background(), cfg)
			if err != nil || result.Recorded != tc.recorded || result.Stopped != tc.stop || len(objects.bodies) != tc.stored {
				t.Fatalf("result %+v error %v objects %d", result, err, len(objects.bodies))
			}
		})
	}
}

func TestCapture_Outcomes(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		fetchErr error
		want     string
		count    int
		pause    bool
	}{
		{"recorded", 200, "Singapore Statutes Online <input type=hidden value=secret>", nil, "denied", 1, true},
		{"missing", 404, "not found", nil, "denied", 1, true},
		{"gone", 410, "not found", nil, "denied", 1, true},
		{"redirect", 302, "", nil, "redirect", 0, false},
		{"denied", 403, "", nil, "denied", 0, true},
		{"unauthorized", 401, "", nil, "denied", 0, true},
		{"throttled", 429, "", nil, "denied", 0, true},
		{"malformed", 200, "Singapore Statutes Online <input", nil, "invalid_body", 0, true},
		{"challenge", 200, "challenge", nil, "denied", 0, true},
		{"unexpected", 418, "", nil, "unexpected_status", 0, false},
		{"too large", 200, "", transport.ErrTooLarge, "invalid_body", 0, true},
		{"encoding", 200, "", transport.ErrEncoding, "invalid_body", 0, true},
		{"server error", 500, "", nil, "failed", 0, false},
		{"failure", 0, "", errors.New("connection"), "failed", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, gate, objects, manifest := configForTest()
			skipToAct(&cfg)
			response := transport.Response{Sent: true, Status: tc.status, Header: map[string][]string{"Content-Type": {"text/html"}}, Body: []byte(tc.body), WireBytes: int64(len(tc.body)), ExpandedBytes: int64(len(tc.body))}
			if tc.status == 0 {
				response.Sent = false
			}
			fetch.responses = []transport.Response{response, response}
			fetch.errs = []error{tc.fetchErr, tc.fetchErr}
			if tc.name == "recorded" || tc.name == "missing" || tc.name == "gone" {
				fetch.responses[1] = transport.Response{Sent: true, Status: 403}
			}
			result, err := Capture(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if result.Stopped != tc.want || len(objects.bodies) != tc.count || (gate.pauses > 0) != tc.pause {
				t.Fatalf("result %+v objects %d pauses %d manifest %s", result, len(objects.bodies), gate.pauses, manifest.String())
			}
			if strings.Contains(manifest.String(), "secret") {
				t.Fatal("secret in manifest")
			}
			for _, body := range objects.bodies {
				if bytes.Contains(body, []byte("secret")) {
					t.Fatal("secret retained")
				}
			}
			if len(store.reservations) != fetch.calls {
				t.Fatalf("reservations %d calls %d", len(store.reservations), fetch.calls)
			}
		})
	}
}
func TestCapture_PermissionAndResume(t *testing.T) {
	for _, kind := range []string{"clock", "future", "stale", "missing"} {
		t.Run(kind, func(t *testing.T) {
			cfg, fetch, store, _, _, _ := configForTest()
			base := cfg.Permission
			cfg.Permission = func() (Permission, error) {
				p, e := base()
				switch kind {
				case "future":
					p.Reviewed = "2026-12-14"
				case "stale":
					p.Reviewed = "2026-12-10"
				case "missing":
					p.Uses = nil
				}
				return p, e
			}
			if kind == "clock" {
				cfg.ClockSynced = false
			}
			result, err := Capture(context.Background(), cfg)
			if err != nil || result.Stopped != "permission" || fetch.calls != 0 || len(store.reservations) != 0 {
				t.Fatalf("result %+v error %v", result, err)
			}
		})
	}
	cfg, fetch, _, _, _, _ := configForTest()
	cfg.Recorded = map[int]Progress{1: {Done: true, Attempts: 1}}
	if _, err := Capture(context.Background(), cfg); err == nil || fetch.calls != 0 {
		t.Fatal("expected resume error")
	}
}
func TestReadCaptureManifest_Identity(t *testing.T) {
	line := manifestLine{Fixture: 1, URL: Candidates()[0], Attempt: "test-f01-r0", Route: ledger.RouteRobots, StartedAt: "2026-01-01T00:00:00Z", Sent: true, Status: 404, Outcome: "missing", Headers: map[string]string{"content-type": "text/plain"}, MediaType: "text/plain", PauseReasons: []string{}, SHA256: strings.Repeat("a", 64)}
	var buf bytes.Buffer
	if err := writeManifest(&buf, line); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCaptureManifest(bytes.NewReader(buf.Bytes()), "test", nil); err != nil {
		t.Fatalf("valid capture rejected: %v", err)
	}
	if _, err := ReadCaptureManifest(bytes.NewReader(buf.Bytes()), "other", nil); err == nil {
		t.Fatal("accepted another capture ID")
	}
	line.URL = Candidates()[1]
	buf.Reset()
	if err := writeManifest(&buf, line); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCaptureManifest(bytes.NewReader(buf.Bytes()), "test", nil); err == nil {
		t.Fatal("accepted another fixture URL")
	}
}

func TestReadManifest_Latest(t *testing.T) {
	encode := func(fixture int, outcome string) string {
		var data bytes.Buffer
		line := manifestLine{Fixture: fixture, Outcome: outcome, Headers: map[string]string{}, PauseReasons: []string{}}
		if outcome == "recorded" || outcome == "missing" {
			line.Sent = true
			line.Status = 200
			if outcome == "missing" {
				line.Status = 404
			}
			line.MediaType = "text/html"
			line.Headers["content-type"] = "text/html"
			line.SHA256 = strings.Repeat("a", 64)
		}
		if err := writeManifest(&data, line); err != nil {
			t.Fatal(err)
		}
		return data.String()
	}
	input := encode(1, "recorded") + encode(1, "interrupted") + encode(2, "missing")
	got, err := ReadManifest(strings.NewReader(input))
	if err != nil || got[1].Done || got[1].Attempts != 2 || !got[2].Done || got[2].Attempts != 1 {
		t.Fatalf("got %v err %v", got, err)
	}
	if _, err := ReadManifest(strings.NewReader(`{"fixture":2,"outcome":"recorded"}` + "\n")); err == nil {
		t.Fatal("accepted incomplete line")
	}
	if _, err := ReadManifest(strings.NewReader("{bad}\n")); err == nil {
		t.Fatal("accepted malformed line")
	}
}
func TestCapture_ResumedExtraOmittedContentType(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	objects, err := sgcache.Open(root, "fixtures", "test")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := objects.Put(context.Background(), []byte(`Singapore Statutes Online <a href="/Act/A">link</a>`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(base, "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	line := manifestLine{Fixture: 2, URL: Candidates()[1], Attempt: "test-f02-r0", Route: ledger.RouteHome, StartedAt: "2026-01-01T00:00:00Z", Sent: true, Status: 200, Outcome: "recorded", SHA256: ref.SHA256, Size: ref.Size, Headers: map[string]string{}, MediaType: "text/html", EvidenceIncomplete: true, PauseReasons: []string{}}
	if err = writeManifest(f, line); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Resume: true, Extra: []string{"https://sso.agc.gov.sg/Act/A"}, Recorded: map[int]Progress{2: {Done: true, Attempts: 1}}, Objects: objects, Manifest: f}
	links := map[string]bool{}
	if err = recordedLinks(context.Background(), cfg, links); err != nil || !links[cfg.Extra[0]] {
		t.Fatalf("links %v error %v", links, err)
	}
}

func TestCapture_RejectsUnprovenExtra(t *testing.T) {
	cfg, fetch, _, _, _, _ := configForTest()
	cfg.Resume = true
	cfg.Recorded = map[int]Progress{}
	for i := 1; i <= 23; i++ {
		cfg.Recorded[i] = Progress{Done: true, Attempts: 1}
	}
	cfg.Extra = []string{"https://sso.agc.gov.sg/Act/A"}
	fetch.responses = []transport.Response{{Sent: true, Status: 403}}
	_, err := Capture(context.Background(), cfg)
	if err == nil || fetch.calls != 0 {
		t.Fatalf("error %v calls %d", err, fetch.calls)
	}
}

func TestCapture_BudgetAndFragment(t *testing.T) {
	cfg, fetch, store, _, _, _ := configForTest()
	skipToAct(&cfg)
	var body strings.Builder
	body.WriteString("Singapore Statutes Online ")
	for i := 0; i < 7; i++ {
		code := string(rune('A' + i))
		cfg.Extra = append(cfg.Extra, "https://sso.agc.gov.sg/Act/"+code)
		body.WriteString(`<a href="/Act/` + code + `">link</a>`)
	}
	for i := 0; i < 11; i++ {
		fetch.responses = append(fetch.responses, transport.Response{Sent: true, Status: 500}, transport.Response{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/html"}}, Body: []byte(body.String())})
	}
	for i := 0; i < 23; i++ {
		fetch.responses = append(fetch.responses, transport.Response{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/html"}}, Body: []byte(body.String())})
	}
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Stopped != "budget" || result.Attempts != 30 || fetch.calls != 30 || len(store.reservations) != 30 {
		t.Fatalf("result %+v error %v calls %d", result, err, fetch.calls)
	}
	cfg, fetch, _, _, _, _ = configForTest()
	cfg.Resume = true
	cfg.Recorded = map[int]Progress{}
	for i := 1; i < 14; i++ {
		cfg.Recorded[i] = Progress{Done: true, Attempts: 1}
	}
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("fragment")}, {Sent: true, Status: 403}}
	result, err = Capture(context.Background(), cfg)
	if err != nil || result.Recorded != 1 || result.Stopped != "denied" {
		t.Fatalf("fragment result %+v error %v", result, err)
	}
}

func TestCapture_DuplicateStops(t *testing.T) {
	cfg, fetch, store, _, _, _ := configForTest()
	store.duplicate = true
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Stopped != "duplicate" || fetch.calls != 0 {
		t.Fatalf("result %+v error %v calls %d", result, err, fetch.calls)
	}
}

func TestCapture_StoppedBeforeSend(t *testing.T) {
	for _, tt := range []struct {
		cause error
		stop  string
	}{{admission.ErrWindowClosed, "window_closed"}, {context.Canceled, "cancelled"}} {
		cfg, fetch, store, gate, _, _ := configForTest()
		gate.before = tt.cause
		result, err := Capture(context.Background(), cfg)
		if err != nil || result.Stopped != tt.stop || fetch.calls != 0 || len(store.reservations) != 0 {
			t.Fatalf("result %+v error %v", result, err)
		}
	}
}

func TestCapture_PauseFailure(t *testing.T) {
	cfg, fetch, _, gate, _, manifest := configForTest()
	failure := errors.New("pause persistence failed")
	gate.failure = failure
	fetch.responses = []transport.Response{{Sent: true, Status: 403}}
	_, err := Capture(context.Background(), cfg)
	if !errors.Is(err, failure) || fetch.calls != 1 || !strings.Contains(manifest.String(), `"outcome":"denied"`) {
		t.Fatalf("error %v calls %d manifest %s", err, fetch.calls, manifest.String())
	}
}

func TestCapture_StorageFailure(t *testing.T) {
	cfg, fetch, _, _, objects, manifest := configForTest()
	objects.failure = errors.New("store failure")
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("Singapore Statutes Online")}}
	_, err := Capture(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected storage failure")
	}
	recorded, err := ReadManifest(bytes.NewReader(manifest.Bytes()))
	if err != nil || recorded[1].Done {
		t.Fatalf("recorded %v error %v manifest %s", recorded, err, manifest.String())
	}
}

func TestCapture_ManifestFailure(t *testing.T) {
	cfg, fetch, _, _, _, _ := configForTest()
	cfg.Manifest = badWriter{}
	fetch.responses = []transport.Response{{Sent: true, Status: 302}}
	if _, err := Capture(context.Background(), cfg); err == nil || fetch.calls != 1 {
		t.Fatalf("err %v calls %d", err, fetch.calls)
	}
}

type badWriter struct{}

func (badWriter) Write([]byte) (int, error) { return 0, fmt.Errorf("write") }
