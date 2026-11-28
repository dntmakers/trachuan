//go:build integration

package embed

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type firstInsertGate struct {
	mu      sync.Mutex
	count   int
	first   chan struct{}
	release chan struct{}
}
type gatedTx struct {
	pgx.Tx
	gate  *firstInsertGate
	first bool
}

func (tx *gatedTx) Exec(ctx context.Context, sql string, args ...interface{}) (pgconn.CommandTag, error) {
	tag, err := tx.Tx.Exec(ctx, sql, args...)
	if err != nil || tx.first {
		return tag, err
	}
	tx.first = true
	tx.gate.mu.Lock()
	tx.gate.count++
	if tx.gate.count == 1 {
		close(tx.gate.first)
	}
	tx.gate.mu.Unlock()
	select {
	case <-tx.gate.release:
	case <-ctx.Done():
		return tag, ctx.Err()
	}
	return tag, nil
}

func TestWriteRows_ConcurrentOppositeOrdersCommit(t *testing.T) {
	url := testdb.New(t)
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ids := make([]int64, 3)
	for i := range ids {
		if err = db.QueryRow(ctx, "INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES('embed',$1,$1,'recipe',$1,$1) RETURNING id", fmt.Sprint(i)).Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(ctx, "INSERT INTO embed_row(recipe_hash,input_sha256,artifact_id,row,token_count) VALUES('recipe','a',$1,0,0)", ids[2]); err != nil {
		t.Fatal(err)
	}
	incumbents := map[string]incumbentRow{"a": {row: store.LookupEmbedRowsRow{ArtifactID: ids[2]}, stale: true}}
	gate := &firstInsertGate{first: make(chan struct{}), release: make(chan struct{})}
	var release sync.Once
	stop := func() { release.Do(func() { close(gate.release) }) }
	defer stop()
	start := make(chan struct{})
	pids := make([]int32, 0, 2)
	results := make(chan error, 2)
	txs := make([]pgx.Tx, 0, 2)
	for range 2 {
		tx, beginErr := db.Begin(ctx)
		if beginErr != nil {
			for _, opened := range txs {
				_ = opened.Rollback(context.Background())
			}
			t.Fatal(beginErr)
		}
		txs = append(txs, tx)
		pids = append(pids, int32(tx.Conn().PgConn().PID()))
	}
	var workers sync.WaitGroup
	defer func() { cancel(); stop(); workers.Wait() }()
	for i, rows := range [][]Row{{{InputSHA256: "a", TokenCount: 1}, {InputSHA256: "b", TokenCount: 1}}, {{InputSHA256: "b", TokenCount: 1}, {InputSHA256: "a", TokenCount: 1}}} {
		workers.Add(1)
		go func(id int64, rows []Row, tx pgx.Tx) {
			defer workers.Done()
			defer func() { _ = tx.Rollback(context.Background()) }()
			<-start
			_, e := writeRows(ctx, store.New(&gatedTx{Tx: tx, gate: gate}), "recipe", id, rows, incumbents)
			if e == nil {
				e = tx.Commit(ctx)
			}
			results <- e
		}(ids[i], rows, txs[i])
	}
	close(start)
	select {
	case <-gate.first:
	case <-ctx.Done():
		t.Fatal("first insert did not finish")
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		if err = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_stat_activity WHERE pid=ANY($1) AND wait_event_type='Lock' AND query LIKE '%UPDATE embed_row%')`, pids).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case result := <-results:
			t.Fatalf("transaction ended before lock wait: %v", result)
		case <-ctx.Done():
			t.Fatal("second insert did not wait on the first")
		case <-ticker.C:
		}
	}
	stop()
	for range 2 {
		select {
		case err = <-results:
			if err != nil {
				t.Errorf("transaction failed: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("transactions did not finish")
		}
	}
	var count int
	var artifactCount int
	if err = db.QueryRow(ctx, "SELECT count(*), count(DISTINCT artifact_id) FROM embed_row WHERE recipe_hash='recipe' AND artifact_id<>$1", ids[2]).Scan(&count, &artifactCount); err != nil || count != 2 || artifactCount != 1 {
		t.Fatalf("rows=%d artifact IDs=%d err=%v", count, artifactCount, err)
	}
}
