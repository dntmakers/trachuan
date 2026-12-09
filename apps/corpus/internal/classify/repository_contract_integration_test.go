//go:build integration

package classify

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/testpg"
	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testPrivateFile(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || int(st.Uid) != os.Geteuid() {
		return errors.New("test private file check failed")
	}
	return nil
}

func recordTestGate(t *testing.T, pool *pgxpool.Pool, roots batchapi.StoreRoots) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT set_config('trachuan.batch_response_contract', '2', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO batch_response_contract (format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at) VALUES (2, 101, 105, repeat('a', 40), repeat('b', 64), now())`); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{roots.OCR, roots.Submissions} {
		if err = batchapi.PublishStoreMarker(root, 101, testPrivateFile); err != nil {
			t.Fatal(err)
		}
	}
}

func classifyInvocation(t *testing.T, pool *pgxpool.Pool, gated bool) *batchapi.Invocation {
	t.Helper()
	roots := batchapi.StoreRoots{OCR: t.TempDir(), Submissions: t.TempDir(), CheckPrivateFile: testPrivateFile}
	if gated {
		recordTestGate(t, pool, roots)
	}
	inv, err := batchapi.OpenInvocation(context.Background(), pool, roots, batchapi.InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := inv.Close(context.Background()); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return inv
}

func contractDatabase(t *testing.T) (*pgxpool.Pool, int64, string) {
	t.Helper()
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	release := testpg.Release(t)
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES('vn',$1,'paused','{}') RETURNING id`, release).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	return db, runID, release
}

func TestScreen_GatedWritesGoThroughTheInvocation(t *testing.T) {
	ctx := context.Background()
	db, runID, release := contractDatabase(t)
	inv := classifyInvocation(t, db, true)
	r, _, client, o := screenFixture(t)
	o.RunID, o.Release = runID, release
	r.Repository = &PGRepository{Pool: db, Contract: inv}
	r.Contract = inv
	r.Client = &responseFixture{fakeClient: client}
	client.beforeCreate = func(requests []batchapi.Request) {
		var message anthropic.Message
		if err := json.Unmarshal([]byte(`{"stop_reason":"end_turn","content":[{"type":"text","text":"{\"codes\":[\"1.1\"]}"}],"usage":{"input_tokens":100,"output_tokens":10}}`), &message); err != nil {
			t.Fatal(err)
		}
		client.results = []batchapi.Result{{CustomID: requests[0].CustomID, Type: "succeeded", Message: message}}
	}
	if _, err := r.Screen(ctx, o, documents(), families()); err != nil {
		t.Fatal(err)
	}
	var id, state string
	if err := db.QueryRow(ctx, `SELECT id, state FROM submission WHERE run_id = $1`, runID).Scan(&id, &state); err != nil || state != "completed" {
		t.Fatalf("submission %s state %s error %v", id, state, err)
	}
	dir, files := responseFiles(t, r, id)
	for _, file := range files {
		if c, err := batchapi.ReadResponseCapture(dir, file.Name(), batchapi.ClassificationCaptures); err != nil || c.Historical {
			t.Fatalf("capture %+v error %v", c, err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE submission SET results = results WHERE id = $1`, id); err == nil || !strings.Contains(err.Error(), "batch response writer_stale") {
		t.Fatalf("autocommit write after enabling: %v", err)
	}
}

func TestPGRepository_RefusesWritesWithoutTheInvocation(t *testing.T) {
	ctx := context.Background()
	db, runID, release := contractDatabase(t)
	r, _, _, o := screenFixture(t)
	o.RunID, o.Release = runID, release
	r.Repository = &PGRepository{Pool: db}
	if _, err := r.Screen(ctx, o, documents(), families()); err == nil || !strings.Contains(err.Error(), "batch response invocation") {
		t.Fatalf("write without the invocation: %v", err)
	}
	var rows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM submission`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("rows %d error %v", rows, err)
	}
}

func TestPGRepository_GateChangedStopsTheWrite(t *testing.T) {
	ctx := context.Background()
	db, runID, release := contractDatabase(t)
	inv := classifyInvocation(t, db, false)
	recordTestGate(t, db, batchapi.StoreRoots{OCR: t.TempDir(), Submissions: t.TempDir()})
	r, _, _, o := screenFixture(t)
	o.RunID, o.Release = runID, release
	r.Repository = &PGRepository{Pool: db, Contract: inv}
	r.Contract = inv
	_, err := r.Screen(ctx, o, documents(), families())
	var contract *batchapi.ContractError
	if !errors.As(err, &contract) || contract.Code != batchapi.CodeGateChanged {
		t.Fatalf("write after the gate changed: %v", err)
	}
}
