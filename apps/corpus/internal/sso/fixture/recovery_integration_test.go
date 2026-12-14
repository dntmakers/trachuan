//go:build integration

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func recoveryLedger(t *testing.T) (context.Context, *ledger.Ledger, *os.File) {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "manifest"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return ctx, ledger.New(pool), f
}

func reserveRecovery(t *testing.T, ctx context.Context, l *ledger.Ledger, id string, retry int32) ledger.Reservation {
	t.Helper()
	r := ledger.Reservation{ID: id, Scope: "fixture:test", Session: "test", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, RetryOrdinal: retry, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 123000, time.UTC), MaxBytes: 2 * limit, MaxAttempts: 30, TotalBytes: 30 * 2 * limit}
	if created, err := l.Reserve(ctx, r); err != nil || !created {
		t.Fatalf("reserve %v %v", created, err)
	}
	return r
}

func TestCapture_BindingSnapshotCleanup(t *testing.T) {
	requireBindingFilesystem(t)
	ctx, l, _ := recoveryLedger(t)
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
	if _, err = sgcache.Open(root, "fixtures", "test"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "manifest")
	binding, err := CreateCaptureBinding(root, path, "test", snapshot.Database, nil, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	reserveRecovery(t, ctx, l, "test-f01-r0", 0)
	snapshot, err = l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err = binding.CleanupEmpty(snapshot); err == nil {
		t.Fatal("capture with reserved attempt removed")
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(root, "fixtures", "test", "binding.json")); err != nil {
		t.Fatal(err)
	}
}

func TestResume_AbandonedTwice(t *testing.T) {
	ctx, l, f := recoveryLedger(t)
	r := reserveRecovery(t, ctx, l, "test-f01-r0", 0)
	first, err := l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		progress, reconcileErr := ReconcileCapture(ctx, f, "test", nil, first, nil)
		if reconcileErr != nil || progress[1].Attempts != 1 || progress[1].Done {
			t.Fatalf("progress %+v error %v", progress, reconcileErr)
		}
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(data, []byte("\n")) != 1 {
		t.Fatalf("line count %d", bytes.Count(data, []byte("\n")))
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 7 || string(fields["outcome"]) != `"abandoned"` {
		t.Fatalf("invalid abandoned fields")
	}
	for _, key := range []string{"outcome", "scope", "attempt", "fixture", "retry", "route", "started_at"} {
		t.Run("wrong-"+key, func(t *testing.T) {
			var changed map[string]json.RawMessage
			if decodeErr := json.Unmarshal(data, &changed); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			changed[key] = json.RawMessage("null")
			raw, marshalErr := json.Marshal(changed)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			bad, createErr := os.Create(filepath.Join(t.TempDir(), "manifest"))
			if createErr != nil {
				t.Fatal(createErr)
			}
			defer func() { _ = bad.Close() }()
			if _, writeErr := bad.Write(append(raw, '\n')); writeErr != nil {
				t.Fatal(writeErr)
			}
			if _, reconcileErr := ReconcileCapture(ctx, bad, "test", nil, first, nil); reconcileErr == nil {
				t.Fatal("wrong abandoned field accepted")
			}
		})
	}
	for key, wrong := range map[string]string{"outcome": `"not-abandoned"`, "scope": `"fixture:other"`, "attempt": `"other-f01-r0"`, "fixture": "2", "retry": "1", "route": `"act"`, "started_at": `"2026-01-01T00:00:00.000000Z"`} {
		t.Run("unequal-"+key, func(t *testing.T) {
			var changed map[string]json.RawMessage
			if decodeErr := json.Unmarshal(data, &changed); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			changed[key] = json.RawMessage(wrong)
			raw, marshalErr := json.Marshal(changed)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			bad, createErr := os.Create(filepath.Join(t.TempDir(), "manifest"))
			if createErr != nil {
				t.Fatal(createErr)
			}
			defer func() { _ = bad.Close() }()
			if _, writeErr := bad.Write(append(raw, '\n')); writeErr != nil {
				t.Fatal(writeErr)
			}
			if _, reconcileErr := ReconcileCapture(ctx, bad, "test", nil, first, nil); reconcileErr == nil {
				t.Fatal("unequal field accepted")
			}
		})
	}
	for _, raw := range [][]byte{
		bytes.Replace(data, []byte(`"fixture":1`), []byte(`"fixture":1.0`), 1),
		bytes.Replace(data, []byte(`"scope":"fixture:test"`), []byte(`"scope":"fixture:test","scope":"fixture:test"`), 1),
		bytes.Replace(data, []byte(`"outcome":"abandoned"`), []byte(`"outcome":"abandoned","extra":true`), 1),
	} {
		bad, createErr := os.Create(filepath.Join(t.TempDir(), "manifest"))
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := bad.Write(raw); writeErr != nil {
			t.Fatal(writeErr)
		}
		_, reconcileErr := ReconcileCapture(ctx, bad, "test", nil, first, nil)
		_ = bad.Close()
		if reconcileErr == nil {
			t.Fatal("malformed abandoned line accepted")
		}
	}
	duplicate, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = duplicate.Close() }()
	if _, err = duplicate.Write(append(bytes.Clone(data), data...)); err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileCapture(ctx, duplicate, "test", nil, first, nil); err == nil {
		t.Fatal("duplicate abandoned line accepted")
	}
	after, err := l.FixtureSnapshot(ctx, "test")
	if err != nil || after.ChargedBytes != r.MaxBytes {
		t.Fatalf("charge %+v error %v", after, err)
	}
	if err = l.Finish(ctx, r.ID, ledger.Completion{Outcome: ledger.OutcomeRefused}); err != nil {
		t.Fatal(err)
	}
	after, err = l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileCapture(ctx, f, "test", nil, after, nil); err == nil {
		t.Fatal("finalized reservation accepted with abandoned line")
	}
}

func TestResume_LedgerSnapshot(t *testing.T) {
	t.Run("missing-object", func(t *testing.T) {
		ctx, l, f := recoveryLedger(t)
		r := ledger.Reservation{ID: "test-f11-r0", Scope: "fixture:test", Session: "test", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), MaxBytes: 2 * limit, MaxAttempts: 30, TotalBytes: 30 * 2 * limit}
		if created, err := l.Reserve(ctx, r); err != nil || !created {
			t.Fatalf("reserve %v %v", created, err)
		}
		status := int32(200)
		if err := l.Finish(ctx, r.ID, ledger.Completion{Sent: true, Status: &status, Outcome: ledger.OutcomeSuccess}); err != nil {
			t.Fatal(err)
		}
		snapshot, err := l.FixtureSnapshot(ctx, "test")
		if err != nil {
			t.Fatal(err)
		}
		line := manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: r.ID, Route: r.Route, StartedAt: r.StartedAt.Format(time.RFC3339), Sent: true, Status: 200, Outcome: "recorded", Headers: map[string]string{"content-type": "text/html"}, MediaType: "text/html", PauseReasons: []string{}, SHA256: strings.Repeat("a", 64), Size: 1}
		if err = writeManifest(f, line); err != nil {
			t.Fatal(err)
		}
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
		if _, err = ReconcileCapture(ctx, f, "test", nil, snapshot, objects); err == nil {
			t.Fatal("missing object accepted")
		}
	})
	ctx, l, f := recoveryLedger(t)
	r := reserveRecovery(t, ctx, l, "test-f01-r0", 0)
	snapshot, err := l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	progress, err := ReconcileCapture(ctx, f, "test", nil, snapshot, nil)
	if err != nil || progress[1].Attempts != 1 {
		t.Fatalf("progress %+v error %v", progress, err)
	}
	wrong := snapshot
	wrong.Rows = append([]ledger.SnapshotRow(nil), snapshot.Rows...)
	wrong.Rows[0].Reservation.Purpose = ledger.PurposeBody
	if _, err = ReconcileCapture(ctx, f, "test", nil, wrong, nil); err == nil {
		t.Fatal("wrong route purpose accepted")
	}
	reserveRecovery(t, ctx, l, "test-f01-r1", 1)
	exhausted, err := l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	progress, err = ReconcileCapture(ctx, f, "test", nil, exhausted, nil)
	if err != nil || progress[1].Attempts != 2 {
		t.Fatalf("exhausted %+v error %v", progress, err)
	}
	if err = f.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(`{"outcome":"abandoned"}`); err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileCapture(ctx, f, "test", nil, snapshot, nil); err == nil {
		t.Fatal("torn line accepted")
	}
	if err = f.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if err = l.Finish(ctx, r.ID, ledger.Completion{Outcome: ledger.OutcomeRefused}); err != nil {
		t.Fatal(err)
	}
	snapshot, err = l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileCapture(ctx, f, "test", nil, snapshot, nil); err == nil {
		t.Fatal("finalized attempt without line accepted")
	}
}

func TestResume_LedgerCrash(t *testing.T) {
	ctx, l, f := recoveryLedger(t)
	r := reserveRecovery(t, ctx, l, "test-f01-r0", 0)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if mkdirErr := os.Mkdir(root, 0700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	objects, err := sgcache.Open(root, "fixtures", "test")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := objects.Put(ctx, []byte("orphan"))
	if err != nil {
		t.Fatal(err)
	}
	before, err := l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileCapture(ctx, f, "test", nil, before, nil); err != nil {
		t.Fatal(err)
	}
	after, err := l.FixtureSnapshot(ctx, "test")
	if err != nil || after.ChargedBytes != r.MaxBytes || after.Rows[0].Completion != nil {
		t.Fatalf("snapshot %+v error %v", after, err)
	}
	if _, err = objects.Read(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if err = l.Finish(ctx, r.ID, ledger.Completion{Outcome: ledger.OutcomeRefused}); err != nil {
		t.Fatal(err)
	}
	after, err = l.FixtureSnapshot(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileCapture(ctx, f, "test", nil, after, objects); err == nil {
		t.Fatal("finalized attempt missing line accepted")
	}
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || created {
		t.Fatalf("old attempt replayed: %v %v", created, reserveErr)
	}
	replayed, err := l.FixtureSnapshot(ctx, "test")
	if err != nil || replayed.ChargedBytes != after.ChargedBytes {
		t.Fatalf("replay changed charge: %+v %v", replayed, err)
	}
	r.ID = "fresh-f01-r0"
	r.Scope = "fixture:fresh"
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || !created {
		t.Fatalf("fresh capture reservation: %v %v", created, reserveErr)
	}
}
