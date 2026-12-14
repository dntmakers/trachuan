package fixture

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

func TestCapture_ResumePolicyClasses(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		number, status         int
		outcome, media         string
		paused, overrun, valid bool
	}{
		{"robots-404", 1, 404, "missing", "text/plain", false, false, true},
		{"robots-410", 1, 410, "missing", "text/plain", false, false, false},
		{"robots-200", 1, 200, "recorded", "text/html", false, false, false},
		{"robots-paused", 1, 404, "missing", "text/plain", true, false, false},
		{"terms-html", 3, 200, "recorded", "text/html", false, false, true},
		{"terms-plain", 3, 200, "recorded", "text/plain", false, false, false},
		{"faq-html", 4, 200, "recorded", "text/html; charset=utf-8", false, false, true},
		{"faq-xhtml", 4, 200, "recorded", "application/xhtml+xml", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			progress := map[int]Progress{1: {Done: true, Attempts: 1}}
			policies := map[int]policyEvidence{1: {line: manifestLine{Route: ledger.RouteRobots, Outcome: "missing", Status: 404, SHA256: "stored"}, completion: &ledger.Completion{}}}
			rows := map[string]*recoveryRow{"robots": {number: 1}}
			if tc.number == 4 {
				progress[3] = Progress{Done: true, Attempts: 1}
				policies[3] = policyEvidence{line: manifestLine{Route: ledger.RouteTerms, Outcome: "recorded", Status: 200, SHA256: "stored", MediaType: "text/html"}, completion: &ledger.Completion{}}
				rows["terms"] = &recoveryRow{number: 3}
			}
			progress[tc.number] = Progress{Done: true, Attempts: 1}
			route := ledger.RouteRobots
			switch tc.number {
			case 3:
				route = ledger.RouteTerms
			case 4:
				route = ledger.RouteFAQ
			}
			policies[tc.number] = policyEvidence{line: manifestLine{Route: route, Outcome: tc.outcome, Status: tc.status, SHA256: "stored", MediaType: strings.Split(tc.media, ";")[0]}, completion: &ledger.Completion{Paused: tc.paused, Overrun: tc.overrun}}
			rows["current"] = &recoveryRow{number: tc.number}
			if err := validatePolicyProgress(progress, policies, rows); err != nil || progress[tc.number].Done != tc.valid {
				t.Fatalf("valid %v progress %+v error %v", tc.valid, progress[tc.number], err)
			}
		})
	}
}

func TestCapture_PolicyRetryAfterClearance(t *testing.T) {
	requireBindingFilesystem(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(base, 0700); err != nil {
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
	db := strings.Repeat("a", 64)
	initial := ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true}
	b, err := CreateCaptureBinding(root, filepath.Join(base, "manifest"), "test", db, nil, initial)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	body := []byte("Singapore Statutes Online")
	ref, err := objects.Put(context.Background(), body)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: at, MaxBytes: 2 * limit}
	status := int32(200)
	c := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeSuccess, Paused: true}
	snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: r.Scope, Database: db, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r, Completion: &c}}}
	line := manifestLine{Fixture: 1, URL: Candidates()[0], Attempt: r.ID, Route: r.Route, StartedAt: at.Format(time.RFC3339), Sent: true, Status: 200, Outcome: "recorded", Headers: map[string]string{"content-type": "text/html", "retry-after": "60"}, MediaType: "text/html", PauseReasons: []string{"policy", "retry_after"}, RetryAfterUntil: "2026-01-01T00:01:00.000000000Z", SHA256: ref.SHA256, Size: ref.Size}
	if err = writeManifest(b, line); err != nil {
		t.Fatal(err)
	}
	progress, err := b.Reconcile(context.Background(), snapshot, objects)
	if err != nil || progress[1].Done || progress[1].Attempts != 1 {
		t.Fatalf("progress %+v error %v", progress, err)
	}
}

func TestCapture_ResumePolicyBlocked(t *testing.T) {
	requireBindingFilesystem(t)
	for _, kind := range []string{"terminal-redirect", "exhausted"} {
		t.Run(kind, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Chmod(base, 0700); err != nil {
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
			path := filepath.Join(base, "manifest")
			db := strings.Repeat("a", 64)
			initial := ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true}
			b, err := CreateCaptureBinding(root, path, "test", db, nil, initial)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = b.Close() }()
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			r := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: at, MaxBytes: 2 * limit}
			snapshot := ledger.FixtureSnapshot{Exists: true, ReadComplete: true, Scope: r.Scope, Database: db, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r}}}
			if kind == "terminal-redirect" {
				status := int32(302)
				snapshot.Rows[0].Completion = &ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeFailure}
				line := manifestLine{Fixture: 1, URL: Candidates()[0], Attempt: r.ID, Route: r.Route, StartedAt: at.Format(time.RFC3339), Sent: true, Status: 302, Outcome: "redirect", Headers: map[string]string{}, PauseReasons: []string{}}
				if err = writeManifest(b, line); err != nil {
					t.Fatal(err)
				}
			} else {
				r.ID = "test-f01-r1"
				r.RetryOrdinal = 1
				snapshot.Rows = append(snapshot.Rows, ledger.SnapshotRow{Reservation: r})
				snapshot.Attempts = 2
				snapshot.ChargedBytes = 4 * limit
			}
			before, err := b.Manifest.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = b.Reconcile(context.Background(), snapshot, objects); err == nil {
				t.Fatal("unresolved policy admitted")
			}
			after, err := b.Manifest.Stat()
			if err != nil || kind == "terminal-redirect" && after.Size() != before.Size() || kind == "exhausted" && after.Size() <= before.Size() {
				t.Fatalf("manifest size: %v %v", after, err)
			}
		})
	}
}
