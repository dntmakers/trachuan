package fixture

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

func TestResume_RejectsOversizeManifestBeforeSync(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err = f.Truncate(int64(manifestTotalLimit) + 1); err != nil {
		t.Fatal(err)
	}
	calls := 0
	snapshot := ledger.FixtureSnapshot{ReadComplete: true, Scope: "fixture:test"}
	_, err = reconcileCapture(context.Background(), f, "test", nil, snapshot, nil, false, func() error { calls++; return nil })
	if err == nil || calls != 0 {
		t.Fatalf("error %v sync calls %d", err, calls)
	}
}

func TestResume_ManyWAFActions(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	line := manyWAFActionsLine()
	if err = writeManifest(f, line); err != nil {
		t.Fatal(err)
	}
	r := ledger.Reservation{ID: line.Attempt, Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), MaxBytes: 2 * limit}
	status := int32(403)
	c := ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeDenied, Paused: true}
	snapshot := ledger.FixtureSnapshot{ReadComplete: true, Exists: true, Scope: r.Scope, Attempts: 1, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r, Completion: &c}}}
	if _, err = ReconcileCapture(context.Background(), f, "test", nil, snapshot, nil); err != nil {
		t.Fatal(err)
	}
}

func TestResume_CorruptManifestDoesNotSync(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err = f.WriteString("{}\n"); err != nil {
		t.Fatal(err)
	}
	snapshot := ledger.FixtureSnapshot{ReadComplete: true, Scope: "fixture:test"}
	calls := 0
	_, err = reconcileCapture(context.Background(), f, "test", nil, snapshot, nil, false, func() error { calls++; return nil })
	if err == nil || calls != 0 {
		t.Fatalf("error %v sync calls %d", err, calls)
	}
	data, readErr := os.ReadFile(f.Name())
	if readErr != nil || string(data) != "{}\n" {
		t.Fatalf("manifest changed: %q error %v", data, readErr)
	}
}

func TestResume_SyncPreviouslyAppended(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	r := ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), MaxBytes: 2 * limit}
	snapshot := ledger.FixtureSnapshot{ReadComplete: true, Exists: true, Scope: r.Scope, Attempts: 1, ChargedBytes: 2 * limit, MaxAttempts: 30, MaxBytes: 30 * 2 * limit, Rows: []ledger.SnapshotRow{{Reservation: r}}}
	failure := errors.New("sync failed")
	for attempt := range 2 {
		calls := 0
		_, err = reconcileCapture(context.Background(), f, "test", nil, snapshot, nil, false, func() error { calls++; return failure })
		if !errors.Is(err, ErrRecoveryWrite) || !errors.Is(err, failure) || calls != 1 {
			t.Fatalf("attempt %d error %v sync calls %d", attempt, err, calls)
		}
	}
}
