package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

func TestResume_WAFActions(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := ledger.Reservation{ID: "test-f11-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: at, MaxBytes: 2 * limit}
	status := int32(403)
	c := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeDenied, Paused: true}
	snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: r.Scope, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r, Completion: &c}}}
	line := manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: r.ID, Route: r.Route, StartedAt: at.Format(time.RFC3339), Sent: true, Status: 403, Outcome: "denied", Headers: map[string]string{}, PauseReasons: []string{"denied"}, WAFActions: []string{"challenge", "redacted", "captcha"}}
	var encoded bytes.Buffer
	if err := writeManifest(&encoded, line); err != nil {
		t.Fatal(err)
	}
	raw := bytes.Clone(encoded.Bytes())
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err = f.Write(raw); err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{`null`, `"challenge"`, `["unknown"]`, `[null]`} {
		fields["waf_actions"] = json.RawMessage(value)
		bad, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.Truncate(0); err != nil {
			t.Fatal(err)
		}
		if _, err = f.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(append(bad, '\n')); err != nil {
			t.Fatal(err)
		}
		if _, err = ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil); err == nil {
			t.Errorf("accepted %s", value)
		}
	}
}

func TestResume_VerifyObjects(t *testing.T) {
	for _, kind := range []string{"valid", "omitted-content-type", "missing-marker", "missing", "modified", "aliased", "wrong-size", "wrong-store", "xhtml"} {
		t.Run(kind, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(base, "sso-v1")
			if mkdirErr := os.Mkdir(root, 0700); mkdirErr != nil {
				t.Fatal(mkdirErr)
			}
			store, err := sgcache.Open(root, "fixtures", "test")
			if err != nil {
				t.Fatal(err)
			}
			body := []byte("Singapore Statutes Online")
			if kind == "missing-marker" {
				body = []byte("unverified page")
			}
			ref, err := store.Put(context.Background(), body)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "fixtures", "test", "objects", ref.SHA256)
			switch kind {
			case "missing":
				if err = os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "modified":
				if err = os.WriteFile(path, bytes.Repeat([]byte("x"), int(ref.Size)), 0600); err != nil {
					t.Fatal(err)
				}
			case "aliased":
				if err = os.Link(path, filepath.Join(base, "alias")); err != nil {
					t.Fatal(err)
				}
			case "wrong-size":
				ref.Size++
			case "wrong-store":
				store, err = sgcache.Open(root, "fixtures", "other")
				if err != nil {
					t.Fatal(err)
				}
			}
			f, err := os.Create(filepath.Join(base, "manifest"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			started := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			r := ledger.Reservation{ID: "test-f11-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: started, MaxBytes: 2 * limit}
			status := int32(200)
			c := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeSuccess}
			snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: r.Scope, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r, Completion: &c}}}
			media := "text/html"
			if kind == "xhtml" {
				media = "application/xhtml+xml"
			}
			line := manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: r.ID, Route: r.Route, StartedAt: started.Format(time.RFC3339), Sent: true, Status: 200, Outcome: "recorded", SHA256: ref.SHA256, Size: ref.Size, Headers: map[string]string{"content-type": media}, MediaType: media, PauseReasons: []string{}}
			if kind == "omitted-content-type" {
				delete(line.Headers, "content-type")
				line.EvidenceIncomplete = true
			}
			if err = writeManifest(f, line); err != nil {
				t.Fatal(err)
			}
			progress, err := ReconcileCapture(context.Background(), f, "test", nil, snapshot, store)
			if kind == "valid" || kind == "omitted-content-type" {
				if err != nil || !progress[11].Done {
					t.Fatalf("progress %+v error %v", progress, err)
				}
			} else if err == nil {
				t.Fatal("invalid retained object accepted")
			}
		})
	}
}

func TestResume_Clearance(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "sso")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = admission.Initialize(dir); err != nil {
		t.Fatal(err)
	}
	session, err := admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "serial"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if err = session.Pause(); err != nil {
		t.Fatal(err)
	}
	if err = session.Resume(true); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(base, "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for _, snapshot := range []ledger.FixtureSnapshot{{Scope: "fixture:test"}, {Scope: "fixture:test", ReadComplete: true, Blocked: true}} {
		if _, err := ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil); err == nil {
			t.Fatal("unverified or blocked ledger accepted")
		}
	}
}

func TestResume_ValidationBeforeAppend(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	open := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: at, MaxBytes: 2 * limit}
	finished := ledger.Reservation{ID: "test-f02-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteHome, Purpose: ledger.PurposeDiscovery, StartedAt: at, MaxBytes: 2 * limit}
	completion := ledger.Completion{Outcome: ledger.OutcomeRefused}
	snapshot := ledger.FixtureSnapshot{ReadComplete: true, Exists: true, Scope: "fixture:test", Attempts: 2, ChargedBytes: 2 * limit, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: open}, {Reservation: finished, Completion: &completion}}}
	if _, err = ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil); err == nil {
		t.Fatal("missing finalized line accepted")
	}
	info, err := f.Stat()
	if err != nil || info.Size() != 0 {
		t.Fatalf("manifest mutated: %v %v", info, err)
	}
}

func TestResume_ExhaustedPolicySyncsAbandonments(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	first := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: at, MaxBytes: 2 * limit}
	second := first
	second.ID = "test-f01-r1"
	second.RetryOrdinal = 1
	snapshot := ledger.FixtureSnapshot{ReadComplete: true, Exists: true, Scope: first.Scope, Attempts: 2, ChargedBytes: 4 * limit, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: first}, {Reservation: second}}}
	syncs := 0
	_, err = reconcileCapture(context.Background(), f, "test", nil, snapshot, nil, true, func() error { syncs++; return f.Sync() })
	if !errors.Is(err, ErrPolicyBlocked) || syncs != 2 {
		t.Fatalf("error %v syncs %d", err, syncs)
	}
	raw, err := os.ReadFile(f.Name())
	if err != nil || bytes.Count(raw, []byte("\n")) != 2 {
		t.Fatalf("lines %d error %v", bytes.Count(raw, []byte("\n")), err)
	}
}

func TestResume_ExhaustedPolicySyncFailure(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	first := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: at, MaxBytes: 2 * limit}
	second := first
	second.ID = "test-f01-r1"
	second.RetryOrdinal = 1
	snapshot := ledger.FixtureSnapshot{ReadComplete: true, Exists: true, Scope: first.Scope, Attempts: 2, ChargedBytes: 4 * limit, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: first}, {Reservation: second}}}
	failure := errors.New("sync failed")
	_, err = reconcileCapture(context.Background(), f, "test", nil, snapshot, nil, true, func() error { return failure })
	if !errors.Is(err, ErrRecoveryWrite) || !errors.Is(err, failure) || errors.Is(err, ErrPolicyBlocked) {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestResume_PauseEvidenceMatchesLedger(t *testing.T) {
	for _, tc := range []struct {
		name    string
		paused  bool
		reasons []string
		valid   bool
	}{
		{"unpaused", false, []string{}, true},
		{"paused", true, []string{"shared"}, true},
		{"missing cause", true, []string{}, false},
		{"unexpected cause", false, []string{"shared"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			r := ledger.Reservation{ID: "test-f11-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: at, MaxBytes: 2 * limit}
			status := int32(500)
			c := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeFailure, Paused: tc.paused}
			snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: r.Scope, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r, Completion: &c}}}
			line := manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: r.ID, Route: r.Route, StartedAt: at.Format(time.RFC3339), Sent: true, Status: 500, Outcome: "failed", Headers: map[string]string{}, PauseReasons: tc.reasons}
			if err = writeManifest(f, line); err != nil {
				t.Fatal(err)
			}
			_, err = ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil)
			if (err == nil) != tc.valid {
				t.Fatalf("valid %v error %v", tc.valid, err)
			}
		})
	}
}

func TestResume_OutcomeClasses(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		status                int32
		outcome               ledger.Outcome
		paused, overrun, want bool
	}{
		{"denied", 403, ledger.OutcomeDenied, true, false, true},
		{"invalid_body", 403, ledger.OutcomeFailure, true, true, false},
		{"invalid_body", 500, ledger.OutcomeFailure, true, false, false},
		{"invalid_body", 302, ledger.OutcomeFailure, true, true, true},
		{"failed", 302, ledger.OutcomeFailure, false, false, false},
		{"failed", 200, ledger.OutcomeFailure, false, false, true},
		{"recorded", 200, ledger.OutcomeSuccess, false, false, true},
	} {
		c := ledger.Completion{Sent: true, Status: &tc.status, Outcome: tc.outcome, Paused: tc.paused, Overrun: tc.overrun}
		if got := matchingOutcome(tc.name, &c); got != tc.want {
			t.Errorf("%s status %d got %v", tc.name, tc.status, got)
		}
	}
}

func TestResume_ExtraProvenance(t *testing.T) {
	for _, tc := range []struct {
		name, body  string
		sourceAfter bool
		valid       bool
	}{
		{"verified", `Singapore Statutes Online <a href="/Act/EXTRA">link</a>`, false, true},
		{"missing-marker", `<a href="/Act/EXTRA">link</a>`, false, false},
		{"not-linked", `Singapore Statutes Online`, false, false},
		{"source-after-reservation", `Singapore Statutes Online <a href="/Act/EXTRA">link</a>`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(base, "sso-v1")
			if err = os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			store, err := sgcache.Open(root, "fixtures", "test")
			if err != nil {
				t.Fatal(err)
			}
			ref, err := store.Put(context.Background(), []byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(base, "manifest"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			source := ledger.Reservation{ID: "test-f11-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: at, MaxBytes: 2 * limit}
			extra := ledger.Reservation{ID: "test-f24-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: at.Add(time.Second), MaxBytes: 2 * limit}
			if tc.sourceAfter {
				extra.StartedAt = at.Add(-time.Second)
			}
			status := int32(200)
			completion := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeSuccess}
			snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: source.Scope, Attempts: 2, ChargedBytes: 2 * limit, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: source, Completion: &completion}, {Reservation: extra}}}
			line := manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: source.ID, Route: source.Route, StartedAt: at.Format(time.RFC3339), Sent: true, Status: 200, Outcome: "recorded", SHA256: ref.SHA256, Size: ref.Size, Headers: map[string]string{"content-type": "text/html"}, MediaType: "text/html", PauseReasons: []string{}}
			if err = writeManifest(f, line); err != nil {
				t.Fatal(err)
			}
			_, err = ReconcileCapture(context.Background(), f, "test", []string{"https://sso.agc.gov.sg/Act/EXTRA"}, snapshot, store)
			if (err == nil) != tc.valid {
				t.Fatalf("valid %v error %v", tc.valid, err)
			}
		})
	}
}

func TestResume_TerminalStatus(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	status := int32(302)
	r := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, RetryOrdinal: 0, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), MaxBytes: 2 * limit}
	c := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeFailure}
	snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: r.Scope, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r, Completion: &c}}}
	if _, reconcileErr := ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil); reconcileErr == nil {
		t.Fatal("finalized attempt without manifest accepted")
	}
	line := manifestLine{Fixture: 1, URL: Candidates()[0], Attempt: r.ID, Route: r.Route, StartedAt: r.StartedAt.Format(time.RFC3339Nano), Sent: true, Status: 302, Outcome: "redirect", Headers: map[string]string{}, PauseReasons: []string{}}
	if writeErr := writeManifest(f, line); writeErr != nil {
		t.Fatal(writeErr)
	}
	progress, err := ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil)
	if err != nil || !progress[1].Done || progress[1].Attempts != 1 {
		t.Fatalf("progress %+v error %v", progress, err)
	}
}
