//go:build integration

package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/apps/corpus/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestMigration_RefusesPopulatedRollback(t *testing.T) {
	ctx := context.Background()
	url := testdb.New(t)
	config, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = db.Close() })
	if _, execErr := db.ExecContext(ctx, `INSERT INTO sso_budget(scope,max_attempts,max_bytes) VALUES ('fixture:test',1,1)`); execErr != nil {
		t.Fatal(execErr)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Down(ctx); err == nil {
		t.Fatal("populated ledger rollback succeeded")
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('sso_budget') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		t.Fatalf("ledger exists=%v err=%v", exists, err)
	}
}

func TestMigration_RejectsUnknownHistoricalOverruns(t *testing.T) {
	ctx := context.Background()
	config, err := pgx.ParseConfig(testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO sso_budget(scope,max_attempts,max_bytes,attempts,charged_bytes) VALUES ('fixture:old',1,10,1,5)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO sso_attempt(id,scope,session_id,route,purpose,retry_ordinal,started_at,max_bytes,sent,outcome,elapsed_ns,wire_bytes,expanded_bytes,paused) VALUES ('old','fixture:old','session','act','body',0,now(),10,true,'success',0,2,3,false)`); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Up(ctx); err == nil {
		t.Fatal("accepted historical completion with unknown overrun")
	}
}

func TestLedger_AttemptLimit(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	l := New(pool)
	r := Reservation{ID: "first", Scope: "fixture:attempt-limit", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 10, MaxAttempts: 1, TotalBytes: 100}
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || !created {
		t.Fatalf("reserve=%v err=%v", created, reserveErr)
	}
	r.ID = "second"
	if _, reserveErr := l.Reserve(ctx, r); !errors.Is(reserveErr, ErrBudget) {
		t.Fatalf("attempt limit: %v", reserveErr)
	}
}

func TestLedger_ConcurrentBudget(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	l := New(pool)
	results := make(chan error, 16)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			created, reserveErr := l.Reserve(ctx, Reservation{ID: fmt.Sprintf("a-%d", i), Scope: "trial:test", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 10, MaxAttempts: 6, TotalBytes: 50})
			if reserveErr == nil && !created {
				reserveErr = errors.New("new reservation reported as replay")
			}
			results <- reserveErr
		}()
	}
	wg.Wait()
	close(results)
	var success, exhausted int
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrBudget):
			exhausted++
		default:
			t.Fatal(err)
		}
	}
	s, err := l.Summary(ctx, "trial:test")
	if err != nil || success != 5 || exhausted != 11 || s.Attempts != 5 || s.Incomplete != 5 || s.ChargedBytes != 50 {
		t.Fatalf("success=%d exhausted=%d summary=%+v err=%v", success, exhausted, s, err)
	}
}

func TestLedger_RunFenceAndImmutableCaps(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('sg','20990101','running',2,'{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	r := Reservation{ID: "a", Scope: fmt.Sprintf("run:%d", id), Session: "session", RunID: id, Generation: 2, Stage: "fetch", Item: strings.Repeat("a", 64), Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 10, MaxAttempts: 2, TotalBytes: 20}
	l := New(pool)
	if created, err := l.Reserve(ctx, r); err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	r.ID = "b"
	r.TotalBytes++
	if _, err := l.Reserve(ctx, r); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed cap: %v", err)
	}
	r.TotalBytes--
	if _, err := pool.Exec(ctx, `UPDATE run SET generation=3 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Reserve(ctx, r); !errors.Is(err, ErrFence) {
		t.Fatalf("stale generation: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE run SET country='vn',generation=2 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Reserve(ctx, r); !errors.Is(err, ErrFence) {
		t.Fatalf("wrong country: %v", err)
	}
}
