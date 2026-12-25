//go:build integration && frameworksproof

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestProofDatabase_RoundTripLeavesNothing(t *testing.T) {
	f := newProofRoundTrip(t)
	req := f.databaseRequest(t)
	require.NoError(t, f.database.Build(t.Context(), req, func(ctx context.Context, conn *pgx.Conn) error {
		if err := f.load(ctx, conn); err != nil {
			return err
		}
		engine, closeEngine, err := f.database.OpenCalibration(ctx, conn)
		if err != nil {
			return err
		}
		defer closeEngine()
		cosine, _, err := engine.CalibrationSearch(ctx, "needle")
		require.NotNil(t, cosine)
		return err
	}))
	f.sealDump(t, req)
	require.Empty(t, f.databases(t))

	result, err := f.database.Evaluate(t.Context(), f.request)
	require.NoError(t, err)
	require.True(t, result.Restored)
	require.True(t, result.Invariant.Pass, "%+v", result.Invariant.Callers)
	require.Equal(t, "evaluated", result.Invariant.MixedCoverage)
	require.Len(t, result.Invariant.Callers, 3)
	require.Greater(t, f.query.opens, 2+3)
	require.Empty(t, f.databases(t))

	var held func()
	require.NoError(t, f.database.Restore(t.Context(), f.release, f.dump, func(ctx context.Context, db proof.RestoredDatabase) error {
		var rel string
		if scanErr := db.Conn.QueryRow(ctx, `SELECT rel FROM release`).Scan(&rel); scanErr != nil {
			return scanErr
		}
		require.Equal(t, f.release, rel)
		engine, closeEngine, openErr := db.OpenEngine(ctx)
		if openErr != nil {
			return openErr
		}
		response, searchErr := engine.Search(ctx, serve.Request{Query: "needle", Limit: 8}, serve.Caller{Readable: func(string, string) bool { return true }})
		if searchErr != nil {
			return searchErr
		}
		require.NotEmpty(t, response.Hits)
		closeEngine()
		held = closeEngine
		return nil
	}))
	held()
	err = f.database.Restore(t.Context(), f.release, f.dump, func(ctx context.Context, db proof.RestoredDatabase) error {
		engine, closeEngine, openErr := db.OpenEngine(ctx)
		if openErr != nil {
			return openErr
		}
		closeEngine()
		_, searchErr := engine.Search(ctx, serve.Request{Query: "needle", Limit: 8}, serve.Caller{Readable: func(string, string) bool { return true }})
		require.Error(t, searchErr)
		return nil
	})
	require.Equal(t, proof.CodeRestore, proof.Code(err))
	require.ErrorContains(t, errors.Unwrap(err.(interface{ Unwrap() []error }).Unwrap()[0]), "closed pool")
	require.Equal(t, map[string]int{"needle": 1, "absent": 1, "unverified": 1}, f.source.calls)
	f.requireClean(t)
}

func TestProofDatabase_CallbackFailuresLeaveNothing(t *testing.T) {
	f := newProofRoundTrip(t)
	f.build(t)
	plain := errors.New("invented")
	for operation, run := range map[string]func(context.Context, func() error) error{
		"build": func(ctx context.Context, use func() error) error {
			return f.database.Build(ctx, f.databaseRequest(t), func(context.Context, *pgx.Conn) error { return use() })
		},
		"evaluate": func(ctx context.Context, use func() error) error {
			req := f.request
			req.InspectRestored = func(context.Context, *pgx.Conn) error { return use() }
			_, err := f.database.Evaluate(ctx, req)
			return err
		},
		"restore": func(ctx context.Context, use func() error) error {
			return f.database.Restore(ctx, f.release, f.dump, func(context.Context, proof.RestoredDatabase) error { return use() })
		},
	} {
		t.Run(operation, func(t *testing.T) {
			err := run(t.Context(), func() error { return proof.WithCode(proof.CodeEvidence, plain) })
			require.ErrorIs(t, err, plain)
			require.Equal(t, proof.CodeEvidence, proof.Code(err))
			require.Empty(t, f.databases(t))

			ctx, cancel := context.WithCancel(t.Context())
			err = run(ctx, func() error { cancel(); return ctx.Err() })
			require.Equal(t, proof.CodeCancelled, proof.Code(err))
			require.Empty(t, f.databases(t))

			require.PanicsWithValue(t, "invented panic", func() { _ = run(t.Context(), func() error { panic("invented panic") }) })
			require.Empty(t, f.databases(t))
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	err := f.database.Restore(ctx, f.release, f.dump, func(ctx context.Context, db proof.RestoredDatabase) error {
		cancel()
		_, _, openErr := db.OpenEngine(ctx)
		return openErr
	})
	require.Equal(t, proof.CodeCancelled, proof.Code(err))
	f.requireClean(t)
}

func TestProofDatabase_OpenCalibrationFailureIsCoded(t *testing.T) {
	f := newProofRoundTrip(t)
	f.database.dumpTool = func(context.Context, lawbuild.Config, string, string) error { return nil }
	var opened error
	err := f.database.Build(t.Context(), f.databaseRequest(t), func(ctx context.Context, conn *pgx.Conn) error {
		_, _, opened = f.database.OpenCalibration(ctx, conn)
		return nil
	})
	require.ErrorIs(t, opened, serve.ErrUnavailable)
	require.Equal(t, proof.CodeBuild, proof.Code(opened))
	require.ErrorIs(t, err, serve.ErrUnavailable)
	require.Equal(t, proof.CodeBuild, proof.Code(err))

	ctx, cancel := context.WithCancel(t.Context())
	err = f.database.Build(ctx, f.databaseRequest(t), func(ctx context.Context, conn *pgx.Conn) error {
		cancel()
		_, _, opened = f.database.OpenCalibration(ctx, conn)
		return opened
	})
	require.Equal(t, proof.CodeCancelled, proof.Code(opened))
	require.Equal(t, proof.CodeCancelled, proof.Code(err))
	f.requireClean(t)
}

func TestProofDatabase_ChangedDumpFailsRestore(t *testing.T) {
	f := newProofRoundTrip(t)
	f.build(t)
	path := f.request.DumpPath
	original, err := os.ReadFile(path)
	require.NoError(t, err)
	changed := append([]byte(nil), original...)
	changed[len(changed)/2] ^= 1
	require.NoError(t, os.WriteFile(path, changed, 0600))
	use := func(context.Context, proof.RestoredDatabase) error { t.Error("callback ran"); return nil }
	require.Equal(t, proof.CodeRestore, proof.Code(f.database.Restore(t.Context(), f.release, f.dump, use)))
	_, err = f.database.Evaluate(t.Context(), f.request)
	require.Equal(t, proof.CodeRestore, proof.Code(err))
	require.NoError(t, os.WriteFile(path, original, 0600))

	script := filepath.Join(f.work, "pg_restore")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\n'"+f.cfg.PgRestore+"' \"$@\"\nstatus=$?\ncase \"$*\" in *--dbname*) /bin/chmod 0644 '"+path+"' ;; esac\nexit $status\n"), 0700))
	require.NoError(t, f.session.Close())
	f.cfg.PgRestore = script
	f.open(t)
	require.Equal(t, proof.CodeUnsafePath, proof.Code(f.database.Restore(t.Context(), f.release, f.dump, use)))
	require.NoError(t, os.Chmod(path, 0600))
	f.requireClean(t)
}

func TestProofDatabase_FailedToolsAreCoded(t *testing.T) {
	f := newProofRoundTrip(t)
	f.build(t)
	require.NoError(t, f.session.Close())
	f.cfg.PgDump, f.cfg.PgRestore = "/usr/bin/false", "/usr/bin/false"
	f.open(t)
	err := f.database.Build(t.Context(), f.databaseRequest(t), func(context.Context, *pgx.Conn) error { return nil })
	require.Equal(t, proof.CodeBuild, proof.Code(err))
	_, err = f.database.Evaluate(t.Context(), f.request)
	require.Equal(t, proof.CodeRestore, proof.Code(err))
	f.requireClean(t)
}

func TestProofDatabase_ToolDeadlineIsNotCancellation(t *testing.T) {
	f := newProofRoundTrip(t)
	f.build(t)
	deadline := fmt.Errorf("invented tool: %w", context.DeadlineExceeded)
	stop := func() {}
	f.database.dumpTool = func(context.Context, lawbuild.Config, string, string) error { stop(); return deadline }
	f.database.restoreTool = func(context.Context, lawbuild.Config, string, string, string) error { stop(); return deadline }
	for _, tc := range []struct {
		name string
		run  func(context.Context) error
		want string
	}{
		{"dump", func(ctx context.Context) error {
			return f.database.Build(ctx, f.databaseRequest(t), func(context.Context, *pgx.Conn) error { return nil })
		}, proof.CodeBuild},
		{"evaluate", func(ctx context.Context) error { _, err := f.database.Evaluate(ctx, f.request); return err }, proof.CodeRestore},
		{"restore", func(ctx context.Context) error {
			return f.database.Restore(ctx, f.release, f.dump, func(context.Context, proof.RestoredDatabase) error { t.Error("callback ran"); return nil })
		}, proof.CodeRestore},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stop = func() {}
			require.Equal(t, tc.want, proof.Code(tc.run(t.Context())))
			ctx, cancel := context.WithCancel(t.Context())
			stop = cancel
			require.Equal(t, proof.CodeCancelled, proof.Code(tc.run(ctx)))
			require.Empty(t, f.databases(t))
		})
	}
	f.requireClean(t)
}

func serialInvariants(t *testing.T) {
	t.Helper()
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
}

func TestProofDatabase_FailedMutationDropIsCleanup(t *testing.T) {
	serialInvariants(t)
	f := newProofRoundTrip(t)
	f.build(t)
	var kept string
	f.query.onOpen = func(opens int) {
		if opens != 1+len(build.InvariantClasses()) {
			return
		}
		names := f.databases(t)
		require.Len(t, names, 2)
		kept = names[1]
		_, err := f.admin.Exec(t.Context(), `COMMENT ON DATABASE `+pgx.Identifier{kept}.Sanitize()+` IS '{"run_key":"`+f.runKey+`"}'`)
		require.NoError(t, err)
	}
	result, err := f.database.Evaluate(t.Context(), f.request)
	require.Equal(t, proof.CodeCleanup, proof.Code(err))
	require.ErrorIs(t, err, proofdb.ErrCleanup)
	require.Zero(t, result)
	require.Equal(t, []string{kept}, f.databases(t))
	require.ErrorIs(t, f.session.Close(), proofdb.ErrCleanup)
}

func TestProofDatabase_EvaluationErrorsAreHard(t *testing.T) {
	serialInvariants(t)
	f := newProofRoundTrip(t)
	f.build(t)
	plain := errors.New("invented")
	open := 1 + len(build.InvariantClasses())
	for _, tc := range []struct {
		name  string
		setup func(context.CancelFunc)
		want  string
	}{
		{"base query", func(context.CancelFunc) {
			f.query.onOpen = func(opens int) {
				if opens == 1 {
					f.damage(t, 0)
				}
			}
		}, proof.CodeRestore},
		{"mutated query", func(context.CancelFunc) {
			f.query.onOpen = func(opens int) {
				if opens == open {
					f.damage(t, 1)
				}
			}
		}, proof.CodeRestore},
		{"cache failure in an ungated case", func(context.CancelFunc) {
			f.query.failure = map[string]error{"unverified": plain}
		}, proof.CodeRuntime},
		{"cancelled mutation", func(cancel context.CancelFunc) {
			f.query.onOpen = func(opens int) {
				if opens == open {
					cancel()
				}
			}
		}, proof.CodeCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.query.opens, f.query.onOpen, f.query.failure = 0, nil, nil
			tc.setup(cancel)
			result, err := f.database.Evaluate(ctx, f.request)
			require.Equal(t, tc.want, proof.Code(err))
			require.Zero(t, result)
			require.Empty(t, f.databases(t))
		})
	}
	f.requireClean(t)
}

func (f *proofRoundTrip) damage(t *testing.T, index int) {
	t.Helper()
	names := f.databases(t)
	require.Greater(t, len(names), index)
	f.database.mu.Lock()
	defer f.database.mu.Unlock()
	for conn := range f.database.connections {
		if conn.Config().Database == names[index] {
			_, err := conn.Exec(context.Background(), `ALTER TABLE control_text RENAME TO invented_text`)
			require.NoError(t, err)
			return
		}
	}
	t.Error("restored connection missing")
}
