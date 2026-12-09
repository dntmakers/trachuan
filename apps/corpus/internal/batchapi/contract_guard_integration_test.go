//go:build integration

package batchapi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const guardGate = `SELECT set_config('trachuan.batch_response_contract', '2', true); INSERT INTO batch_response_contract (format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at) VALUES (2, 101, 105, repeat('a', 40), repeat('b', 64), now())`

type guardFixture struct {
	url   string
	pool  *pgxpool.Pool
	roots StoreRoots
}

func newGuardFixture(t *testing.T) guardFixture {
	t.Helper()
	url := testdb.New(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	base := t.TempDir()
	roots := StoreRoots{OCR: filepath.Join(base, "ocr"), Submissions: filepath.Join(base, "submissions"), CheckPrivateFile: testPrivateFile}
	for _, dir := range []string{roots.OCR, roots.Submissions} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return guardFixture{url: url, pool: pool, roots: roots}
}

func (f guardFixture) open(t *testing.T, ctx context.Context, mode InvocationMode) (*Invocation, error) {
	t.Helper()
	inv, err := OpenInvocation(ctx, f.pool, f.roots, mode)
	if err == nil {
		t.Cleanup(func() { _ = inv.Close(context.Background()) })
	}
	return inv, err
}

func (f guardFixture) gate(t *testing.T, ctx context.Context) {
	t.Helper()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, statement := range strings.Split(guardGate, "; ") {
		if _, err = tx.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func guardedInsert(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `INSERT INTO run (country, rel, state, snapshot) VALUES ('vn', '20990101_9', 'failed', '{}')`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO submission (id, run_id, stage, provider, screen_hash, recipe, families, item_list, item_list_hash, state, created_at, budget, budget_micro_usd, reserved_micro_usd) SELECT repeat('a', 32), id, 'classify', 'anthropic', repeat('b', 64), '{}', '{}', '[]', repeat('c', 64), 'failed', now(), 'pilot', 15000000, 0 FROM run WHERE rel = '20990101_9'`)
	return err
}

func exclusiveInvocationLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool) bool {
	t.Helper()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var taken bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, invocationLockKey).Scan(&taken); err != nil {
		t.Fatal(err)
	}
	if taken {
		if _, err = conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, invocationLockKey); err != nil {
			t.Fatal(err)
		}
	}
	return taken
}

func TestOpenInvocation_EmptyGateSelectsOldFormat(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := f.open(t, ctx, InvocationWrite)
	if err != nil || inv.Version2() {
		t.Fatalf("invocation %+v error %v", inv, err)
	}
	if err = inv.WriteTx(ctx, f.pool, func(tx pgx.Tx) error { return guardedInsert(ctx, tx) }); err != nil {
		t.Fatalf("old-format write refused: %v", err)
	}
}

func TestOpenInvocation_MarkerWithoutGateRefuses(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for name, setup := range map[string]func(t *testing.T, root string) string{
		"valid": func(t *testing.T, root string) string {
			must(t, PublishStoreMarker(root, 101, testPrivateFile))
			return CodeGateMissing
		},
		"invalid": func(t *testing.T, root string) string {
			must(t, os.WriteFile(filepath.Join(root, StoreMarkerName), []byte("x"), 0600))
			return CodeGateMissing
		},
		"symlink": func(t *testing.T, root string) string {
			must(t, os.Symlink(filepath.Join(root, "absent"), filepath.Join(root, StoreMarkerName)))
			return CodeGateMissing
		},
		"root is a file": func(t *testing.T, root string) string {
			must(t, os.Remove(root))
			must(t, os.WriteFile(root, nil, 0600))
			return CodeMarkerInvalid
		},
	} {
		for _, pick := range []func(StoreRoots) string{func(r StoreRoots) string { return r.OCR }, func(r StoreRoots) string { return r.Submissions }} {
			f := newGuardFixture(t)
			want := setup(t, pick(f.roots))
			for _, mode := range []InvocationMode{InvocationWrite, InvocationReadOnly} {
				if _, err := f.open(t, ctx, mode); contractCode(err) != want {
					t.Fatalf("%s mode %d: want %s, got %v", name, mode, want, err)
				}
			}
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpenInvocation_SelectsAfterTakingTheLock(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	record := func(context.Context) error {
		f.gate(t, ctx)
		for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
			if err := PublishStoreMarker(root, 101, testPrivateFile); err != nil {
				return err
			}
		}
		return nil
	}
	inv, err := openInvocation(ctx, f.pool, f.roots, InvocationWrite, record)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inv.Close(context.Background()) })
	if !inv.Version2() {
		t.Fatal("a gate recorded before the lock was not selected")
	}
	if err = inv.WriteTx(ctx, f.pool, func(tx pgx.Tx) error { return guardedInsert(ctx, tx) }); err != nil {
		t.Fatalf("version-2 write refused: %v", err)
	}
}

func TestOpenInvocation_LockConnectionUsesThePoolConfig(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	separator := "?"
	if strings.Contains(f.url, "?") {
		separator = "&"
	}
	pool, err := pgxpool.New(ctx, f.url+separator+"pool_max_conns=3")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	f.pool = pool
	inv, err := f.open(t, ctx, InvocationWrite)
	if err != nil {
		t.Fatalf("lock connection rejected pool parameters: %v", err)
	}
	if err = inv.CheckProviderCall(ctx, false); err != nil {
		t.Fatal(err)
	}
}

func TestOpenInvocation_GateNeedsBothMarkers(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	f.gate(t, ctx)
	if _, err := f.open(t, ctx, InvocationWrite); contractCode(err) != CodeMarkerMissing {
		t.Fatalf("no markers: %v", err)
	}
	if err := PublishStoreMarker(f.roots.OCR, 101, testPrivateFile); err != nil {
		t.Fatal(err)
	}
	if _, err := f.open(t, ctx, InvocationWrite); contractCode(err) != CodeMarkerMissing {
		t.Fatalf("one marker: %v", err)
	}
	if err := PublishStoreMarker(f.roots.Submissions, 100, testPrivateFile); err != nil {
		t.Fatal(err)
	}
	if _, err := f.open(t, ctx, InvocationReadOnly); contractCode(err) != CodeMarkerInvalid {
		t.Fatalf("other baseline: %v", err)
	}
	if err := os.Remove(filepath.Join(f.roots.Submissions, StoreMarkerName)); err != nil {
		t.Fatal(err)
	}
	if err := PublishStoreMarker(f.roots.Submissions, 101, testPrivateFile); err != nil {
		t.Fatal(err)
	}
	inv, err := f.open(t, ctx, InvocationWrite)
	if err != nil || !inv.Version2() {
		t.Fatalf("invocation %+v error %v", inv, err)
	}
	if gate, ok := inv.Gate(); !ok || gate.ReaderBaselineSequence != 101 || gate.EnablingReleaseSequence != 105 {
		t.Fatalf("gate %+v", gate)
	}
	if err = inv.WriteTx(ctx, f.pool, func(tx pgx.Tx) error { return guardedInsert(ctx, tx) }); err != nil {
		t.Fatalf("version-2 write refused: %v", err)
	}
	_, err = f.pool.Exec(ctx, `UPDATE submission SET results = '{}'`)
	if err == nil || !strings.Contains(err.Error(), "batch response writer_stale") {
		t.Fatalf("autocommit write after enabling: %v", err)
	}
}

func TestOpenInvocation_CatalogGapsRefuse(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for name, change := range map[string]string{
		"disabled trigger":  `ALTER TABLE submission DISABLE TRIGGER submission_batch_response_guard`,
		"dropped trigger":   `DROP TRIGGER classification_attempt_batch_response_truncate ON classification_attempt`,
		"conditional":       `DROP TRIGGER ocr_check_attempt_batch_response_guard ON ocr_check_attempt; CREATE TRIGGER ocr_check_attempt_batch_response_guard BEFORE INSERT OR UPDATE OR DELETE ON ocr_check_attempt FOR EACH ROW WHEN (true) EXECUTE FUNCTION batch_response_guard()`,
		"after trigger":     `DROP TRIGGER submission_batch_response_guard ON submission; CREATE TRIGGER submission_batch_response_guard AFTER INSERT OR UPDATE OR DELETE ON submission FOR EACH ROW EXECUTE FUNCTION batch_response_guard()`,
		"database default":  `DO $$ BEGIN EXECUTE format('ALTER DATABASE %I SET trachuan.batch_response_contract = %L', current_database(), '2'); END $$`,
		"role default":      `DO $$ BEGIN EXECUTE format('ALTER ROLE %I IN DATABASE %I SET trachuan.batch_response_contract = %L', current_user, current_database(), ''); END $$`,
		"replica by option": "",
		"setting by option": "",
	} {
		t.Run(name, func(t *testing.T) {
			f := newGuardFixture(t)
			if change != "" {
				if _, err := f.pool.Exec(ctx, change); err != nil {
					t.Fatal(err)
				}
				f.pool.Reset()
			} else {
				option := "-c trachuan.batch_response_contract=2"
				if name == "replica by option" {
					option = "-c session_replication_role=replica"
				}
				cfg, err := pgxpool.ParseConfig(f.url)
				if err != nil {
					t.Fatal(err)
				}
				cfg.ConnConfig.RuntimeParams["options"] = option
				if f.pool, err = pgxpool.NewWithConfig(ctx, cfg); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(f.pool.Close)
			}
			if _, err := f.open(t, ctx, InvocationReadOnly); contractCode(err) != CodeGuardMissing {
				t.Fatalf("catalog gap opened: %v", err)
			}
		})
	}
}

func TestOpenInvocation_SharedLockUntilClose(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	first, err := f.open(t, ctx, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.open(t, ctx, InvocationWrite)
	if err != nil {
		t.Fatalf("second worker refused: %v", err)
	}
	if exclusiveInvocationLock(t, ctx, f.pool) {
		t.Fatal("record lock taken while invocations run")
	}
	if err = first.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err = second.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if !exclusiveInvocationLock(t, ctx, f.pool) {
		t.Fatal("closed invocations kept the lock")
	}
	conn, err := f.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, invocationLockKey); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, invocationLockKey) }()
	if _, err = f.open(t, ctx, InvocationWrite); contractCode(err) != CodeWorkshopBusy {
		t.Fatalf("open during record: %v", err)
	}
	if _, err = f.open(t, ctx, InvocationReadOnly); err != nil {
		t.Fatalf("read-only open during record: %v", err)
	}
}

func TestInvocation_LockLostRefusesCallsAndWrites(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := f.open(t, ctx, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	if err = inv.CheckProviderCall(ctx, false); err != nil {
		t.Fatal(err)
	}
	terminateSession(t, ctx, f.pool, inv.pid)
	if err = inv.CheckProviderCall(ctx, false); contractCode(err) != CodeLockLost {
		t.Fatalf("provider call after lost lock: %v", err)
	}
	if err = inv.CheckProviderCall(ctx, true); err != nil {
		t.Fatalf("token count after lost lock: %v", err)
	}
	if err = inv.WriteTx(ctx, f.pool, func(tx pgx.Tx) error { return guardedInsert(ctx, tx) }); contractCode(err) != CodeLockLost {
		t.Fatalf("write after lost lock: %v", err)
	}
	var rows int
	if err = f.pool.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("write committed after lost lock: %d %v", rows, err)
	}
}

func TestInvocation_ReadOnlyCountsTokensOnly(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := f.open(t, ctx, InvocationReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	if err = inv.CheckProviderCall(ctx, true); err != nil {
		t.Fatalf("token count refused: %v", err)
	}
	if err = inv.CheckProviderCall(ctx, false); contractCode(err) != CodeReadOnly {
		t.Fatalf("provider call in read-only mode: %v", err)
	}
	if err = inv.WriteTx(ctx, f.pool, func(pgx.Tx) error { return nil }); contractCode(err) != CodeReadOnly {
		t.Fatalf("write in read-only mode: %v", err)
	}
	if !exclusiveInvocationLock(t, ctx, f.pool) {
		t.Fatal("read-only invocation took the lock")
	}
}

func TestInvocation_GateChangedStopsAStaleSelection(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := f.open(t, ctx, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	f.gate(t, ctx)
	if err = inv.WriteTx(ctx, f.pool, func(tx pgx.Tx) error { return guardedInsert(ctx, tx) }); contractCode(err) != CodeGateChanged {
		t.Fatalf("write after the gate changed: %v", err)
	}
}

func TestInvocation_SessionSettingRefusesTheTransaction(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := f.open(t, ctx, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(f.url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["options"] = "-c trachuan.batch_response_contract=2"
	tainted, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tainted.Close()
	if err = inv.WriteTx(ctx, tainted, func(tx pgx.Tx) error { return guardedInsert(ctx, tx) }); contractCode(err) != CodeGuardMissing {
		t.Fatalf("write on a preset session: %v", err)
	}
}

func TestInvocation_ConcurrentWorkersShareTheLockConnection(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := f.open(t, ctx, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8*20)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				errs <- inv.CheckProviderCall(ctx, false)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(fmt.Errorf("concurrent liveness check: %w", err))
		}
	}
}

func terminateSession(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pid int32) {
	t.Helper()
	var terminated bool
	if err := pool.QueryRow(ctx, `SELECT pg_terminate_backend($1)`, pid).Scan(&terminated); err != nil || !terminated {
		t.Fatalf("terminate %v error %v", terminated, err)
	}
	waitSessionGone(t, ctx, pool, pid)
}

func waitSessionGone(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pid int32) {
	t.Helper()
	for {
		var alive bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_stat_activity WHERE pid = $1)`, pid).Scan(&alive); err != nil {
			t.Fatal(err)
		}
		if !alive {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		default:
		}
	}
}

func TestInvocation_CloseReleasesTheLockBeforeReturning(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	for range 50 {
		var workers []*Invocation
		for range 4 {
			inv, err := OpenInvocation(ctx, f.pool, f.roots, InvocationWrite)
			if err != nil {
				t.Fatal(err)
			}
			workers = append(workers, inv)
		}
		for _, inv := range workers {
			if err := inv.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if !exclusiveInvocationLock(t, ctx, f.pool) {
			t.Fatal("the lock outlived Close")
		}
	}
}

func TestInvocation_CloseReleasesWithACancelledContext(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := OpenInvocation(ctx, f.pool, f.roots, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err = inv.Close(cancelled); err != nil {
		t.Fatalf("close with a cancelled context: %v", err)
	}
	if !exclusiveInvocationLock(t, ctx, f.pool) {
		t.Fatal("a cancelled close kept the lock")
	}
}

func TestInvocation_CloseAfterTheSessionDiedIsQuiet(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := OpenInvocation(ctx, f.pool, f.roots, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	terminateSession(t, ctx, f.pool, inv.pid)
	for range 2 {
		if err = inv.Close(ctx); err != nil {
			t.Fatalf("close after the session died: %v", err)
		}
	}
	if !exclusiveInvocationLock(t, ctx, f.pool) {
		t.Fatal("a dead session kept the lock")
	}
	if err = inv.CheckProviderCall(ctx, false); contractCode(err) != CodeLockLost {
		t.Fatalf("provider call after close: %v", err)
	}
}

func TestInvocation_CloseReportsAFailedReleaseOnALiveSession(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := OpenInvocation(ctx, f.pool, f.roots, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = inv.conn.Exec(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if _, err = inv.conn.Exec(ctx, `SELECT 1 / 0`); err == nil {
		t.Fatal("division by zero succeeded")
	}
	if inv.conn.IsClosed() {
		t.Fatal("a statement error closed the session")
	}
	pid := inv.pid
	if err = inv.Close(ctx); err == nil {
		t.Fatal("a release that failed on a live session was reported as done")
	}
	if err = inv.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
	waitSessionGone(t, ctx, f.pool, pid)
	if !exclusiveInvocationLock(t, ctx, f.pool) {
		t.Fatal("the lock outlived its session")
	}
}

func TestInvocation_CloseAfterADroppedSocketIsQuiet(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGuardFixture(t)
	inv, err := OpenInvocation(ctx, f.pool, f.roots, InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	if err = inv.conn.PgConn().Conn().Close(); err != nil {
		t.Fatal(err)
	}
	waitSessionGone(t, ctx, f.pool, inv.pid)
	if err = inv.Close(ctx); err != nil {
		t.Fatalf("close after the socket dropped: %v", err)
	}
	if !exclusiveInvocationLock(t, ctx, f.pool) {
		t.Fatal("a dropped session kept the lock")
	}
}
