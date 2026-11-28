package pgdrop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRetry_BusyThenSucceeds(t *testing.T) {
	attempts := 0
	err, _ := retry(context.Background(), func() error {
		attempts++
		if attempts < 3 {
			return &pgconn.PgError{Code: "55006"}
		}
		return nil
	}, func(context.Context) error { return nil })
	if err != nil || attempts != 3 {
		t.Fatalf("attempts=%d error=%v", attempts, err)
	}
}

func TestRetry_OtherErrorReturnsImmediately(t *testing.T) {
	failure := errors.New("failure")
	attempts := 0
	err, _ := retry(context.Background(), func() error { attempts++; return failure }, func(context.Context) error { t.Fatal("waited after other error"); return nil })
	if !errors.Is(err, failure) || attempts != 1 {
		t.Fatalf("attempts=%d error=%v", attempts, err)
	}
}

func TestRetry_Cancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	err, _ := retry(ctx, func() error { cancel(); return &pgconn.PgError{Code: "55006"} }, func(ctx context.Context) error { return ctx.Err() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
}

type fakeExecutor struct {
	statements []string
}

func (f *fakeExecutor) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	f.statements = append(f.statements, sql)
	if sql != `DROP DATABASE "fixture"` {
		return pgconn.CommandTag{}, errors.New("unexpected statement")
	}
	if len(f.statements) < 3 {
		return pgconn.CommandTag{}, &pgconn.PgError{Code: "55006"}
	}
	return pgconn.NewCommandTag("DROP DATABASE"), nil
}

func TestDropOnly_RetriesWithoutTerminating(t *testing.T) {
	conn := &fakeExecutor{}
	if err := dropOnly(context.Background(), conn, "fixture", func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(conn.statements) != 3 {
		t.Fatalf("statements: %v", conn.statements)
	}
}

type cancelDuringDrop struct {
	cancel       context.CancelFunc
	statementErr error
}

func (f *cancelDuringDrop) Exec(ctx context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
	f.cancel()
	f.statementErr = ctx.Err()
	return pgconn.CommandTag{}, &pgconn.PgError{Code: "55006"}
}

func TestDropOnly_CallerCancellationDoesNotCancelStatement(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := &cancelDuringDrop{cancel: cancel}
	err := DropOnly(ctx, conn, "fixture")
	if conn.statementErr != nil {
		t.Errorf("drop statement context cancelled: %v", conn.statementErr)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
}

type invalidDatabase struct {
	statements []string
}

func (f *invalidDatabase) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	f.statements = append(f.statements, sql)
	return pgconn.NewCommandTag("OK"), nil
}

func TestDrop_InvalidDatabaseUsesNormalDrop(t *testing.T) {
	conn := &invalidDatabase{}
	if err := Drop(context.Background(), conn, "invalid"); err != nil {
		t.Fatal(err)
	}
	if len(conn.statements) != 2 || !strings.Contains(conn.statements[0], "pg_terminate_backend") || conn.statements[1] != `DROP DATABASE "invalid"` {
		t.Fatalf("statements = %v", conn.statements)
	}
}

func TestDropOnly_InvalidDatabaseErrorReturnsImmediately(t *testing.T) {
	conn := &errorExecutor{err: &pgconn.PgError{Code: "55000", Message: "invalid database"}}
	err := DropOnly(context.Background(), conn, "invalid")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55000" || conn.calls != 1 {
		t.Fatalf("calls=%d error=%v", conn.calls, err)
	}
}

type errorExecutor struct {
	err   error
	calls int
}

func (f *errorExecutor) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	f.calls++
	return pgconn.CommandTag{}, f.err
}

type busyThenTimeout struct {
	cancel context.CancelFunc
	calls  int
}

func (f *busyThenTimeout) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	f.calls++
	if f.calls == 1 {
		return pgconn.CommandTag{}, &pgconn.PgError{Code: "55006"}
	}
	f.cancel()
	return pgconn.CommandTag{}, context.DeadlineExceeded
}

func TestDropOnly_StatementTimeoutAfterBusy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := &busyThenTimeout{cancel: cancel}
	err := dropOnly(ctx, conn, "fixture", func(context.Context) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "fixture") || !strings.Contains(err.Error(), "may be invalid; drop it again") {
		t.Fatalf("expected statement timeout with recovery advice, got %v", err)
	}
}

type retryBudgetExecutor struct {
	calls      int
	firstDelay time.Duration
}

func (f *retryBudgetExecutor) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	f.calls++
	if f.calls == 1 && f.firstDelay > 0 {
		time.Sleep(f.firstDelay) //nolint:forbidigo // synthetic slow database response
	}
	return pgconn.CommandTag{}, &pgconn.PgError{Code: "55006"}
}

func TestDropOnly_RetryBudget(t *testing.T) {
	for _, tc := range []struct {
		name       string
		firstDelay time.Duration
		minCalls   int
		maxCalls   int
		wantTime   time.Duration
	}{
		{"retries until budget", 0, 2, 0, 10 * time.Second},
		{"first attempt exceeds budget", 11 * time.Second, 1, 1, 11 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conn := &retryBudgetExecutor{firstDelay: tc.firstDelay}
				start := time.Now()
				err := DropOnly(context.Background(), conn, "fixture")
				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) || pgErr.Code != "55006" || conn.calls < tc.minCalls || (tc.maxCalls > 0 && conn.calls > tc.maxCalls) || time.Since(start) != tc.wantTime {
					t.Fatalf("calls=%d elapsed=%v error=%v", conn.calls, time.Since(start), err)
				}
			})
		})
	}
}

func TestDropOnly_RetryBoundReturnsBusy(t *testing.T) {
	ctx := context.Background()
	bounded, stop := context.WithCancel(ctx)
	defer stop()
	busy := &pgconn.PgError{Code: "55006"}
	conn := &errorExecutor{err: busy}
	err := dropOnlyBounded(ctx, bounded, conn, "fixture", func(context.Context) error { stop(); return bounded.Err() })
	if !errors.Is(err, busy) || conn.calls != 1 {
		t.Fatalf("calls=%d error=%v", conn.calls, err)
	}
}

func TestDropOnly_CancelDuringRetryWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := &errorExecutor{err: &pgconn.PgError{Code: "55006"}}
	err := dropOnly(ctx, conn, "fixture", func(waitCtx context.Context) error { cancel(); return waitCtx.Err() })
	if !errors.Is(err, context.Canceled) || conn.calls != 1 {
		t.Fatalf("calls=%d error=%v", conn.calls, err)
	}
}

func TestDropOnly_LastStatementErrorAfterBusy(t *testing.T) {
	ctx := context.Background()
	bounded, stop := context.WithCancel(ctx)
	defer stop()
	failure := errors.New("statement failed")
	conn := &busyThenFailure{cancel: stop, failure: failure}
	err := dropOnlyBounded(ctx, bounded, conn, "fixture", func(context.Context) error { return nil })
	if !errors.Is(err, failure) || conn.calls != 2 {
		t.Fatalf("calls=%d error=%v", conn.calls, err)
	}
}

type busyThenFailure struct {
	cancel  context.CancelFunc
	failure error
	calls   int
}

func (f *busyThenFailure) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	f.calls++
	if f.calls == 1 {
		return pgconn.CommandTag{}, &pgconn.PgError{Code: "55006"}
	}
	f.cancel()
	return pgconn.CommandTag{}, f.failure
}
