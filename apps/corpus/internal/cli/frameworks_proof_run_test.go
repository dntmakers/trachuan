//go:build frameworksproof

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	"danny.vn/trachuan/internal/builderurl"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/stretchr/testify/require"
)

type proofRunTrace struct {
	env     proof.Env
	calls   []string
	fail    map[string]error
	during  func(*proofdb.Session)
	session *proofdb.Session
}

func proofRunBuilder(t *testing.T, host string) string {
	t.Helper()
	canonical, err := builderurl.Canonical("postgres://invented:secret@" + host + ":1/postgres")
	require.NoError(t, err)
	return canonical
}

func newProofRunTrace(t *testing.T) *proofRunTrace {
	t.Helper()
	cfg := proofServicesConfig(t)
	cfg.BuilderDatabaseURL = proofRunBuilder(t, "127.0.0.1")
	id := strings.Repeat("ab", 16)
	require.NoError(t, os.MkdirAll(filepath.Join(cfg.WorkDir, "proof", id), 0700))
	return &proofRunTrace{env: proof.Env{Config: cfg, Work: cfg.WorkDir, ID: id}, fail: map[string]error{}}
}

func (r *proofRunTrace) call(name string) error {
	r.calls = append(r.calls, name)
	return r.fail[name]
}

func (r *proofRunTrace) steps(t *testing.T) proofRunSteps {
	frozen, services := &proof.Frozen{ID: r.env.ID}, &proof.RunServices{}
	held := func(locks *proof.Locks) {
		require.NotNil(t, locks.ProofLock())
		require.Equal(t, proof.CodeLocked, r.lock(t))
	}
	return proofRunSteps{
		open: func(_ context.Context, env proof.Env, opts proof.VerifyOptions, locks *proof.Locks) (*proof.Frozen, error) {
			held(locks)
			require.Equal(t, r.env.ID, env.ID)
			require.Equal(t, proof.VerifyOptions{SnapshotOnly: true}, opts)
			return frozen, r.call("open")
		},
		services: func(_ context.Context, _ build.Config, f *proof.Frozen) (*proof.RunServices, error) {
			require.Same(t, frozen, f)
			return services, r.call("services")
		},
		collect: func(_ context.Context, _ proof.Env, f *proof.Frozen, locks *proof.Locks, s *proof.RunServices, session *proofdb.Session) (proofRunOutput, error) {
			held(locks)
			require.Same(t, frozen, f)
			require.Same(t, services, s)
			r.session = session
			err := r.call("collect")
			if r.during != nil {
				r.during(session)
			}
			return r.output(), err
		},
	}
}

func (r *proofRunTrace) run(ctx context.Context, t *testing.T) error {
	return collectProofRun(ctx, r.env, r.steps(t), func(_ context.Context, locks *proof.Locks, output proofRunOutput) error {
		require.NotNil(t, locks.ProofLock())
		require.Equal(t, proof.CodeLocked, r.lock(t))
		require.Equal(t, r.output(), output)
		require.ErrorIs(t, r.session.Close(), proofdb.ErrCleanup)
		return r.call("use")
	})
}

func (r *proofRunTrace) output() proofRunOutput {
	return proofRunOutput{
		AssembledRun: proof.AssembledRun{Record: proof.Record{ID: r.env.ID, Stage: "run"}, Files: map[string][]byte{"invented.jsonl": []byte("{}\n")}},
		roots:        proof.Roots{ID: r.env.ID},
	}
}

func (r *proofRunTrace) lock(t *testing.T) string {
	t.Helper()
	locks, err := proof.LockProof(r.env.Work, r.env.ID)
	locks.Close()
	return proof.Code(err)
}

func TestCollectProofRun_UsesTheRunAfterTheSessionClosesWithoutPassingIt(t *testing.T) {
	r := newProofRunTrace(t)
	require.Equal(t, proof.CodeEvidence, proof.Code(r.run(t.Context(), t)))
	require.Equal(t, []string{"open", "services", "collect", "use"}, r.calls)
	require.Empty(t, r.lock(t))
}

func TestCollectProofRun_StopsAndReleasesOnFailure(t *testing.T) {
	order := []string{"open", "services", "collect", "use"}
	for i, name := range order {
		r := newProofRunTrace(t)
		stop := proof.WithCode(proof.CodeRestore, errors.New("invented"))
		r.fail[name] = stop
		require.ErrorIs(t, r.run(t.Context(), t), stop, name)
		require.Equal(t, order[:i+1], r.calls, name)
		require.Empty(t, r.lock(t), name)
	}
	for name, cause := range map[string]error{"clean collection": nil, "failed collection": proof.WithCode(proof.CodeRestore, errors.New("invented"))} {
		t.Run(name, func(t *testing.T) {
			r := newProofRunTrace(t)
			r.fail["collect"] = cause
			r.during = func(session *proofdb.Session) { require.NoError(t, session.Close()) }
			err := r.run(t.Context(), t)
			require.Equal(t, proof.CodeCleanup, proof.Code(err))
			if cause != nil {
				require.ErrorIs(t, err, cause)
			}
			require.Equal(t, order[:3], r.calls)
			require.Empty(t, r.lock(t))
		})
	}
	t.Run("panic", func(t *testing.T) {
		r := newProofRunTrace(t)
		r.during = func(*proofdb.Session) { panic("invented") }
		require.Panics(t, func() { _ = r.run(t.Context(), t) })
		require.ErrorIs(t, r.session.Close(), proofdb.ErrCleanup)
		require.Empty(t, r.lock(t))
	})
}

func TestCollectProofRun_RefusesBeforeOpening(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*testing.T, *proofRunTrace) context.Context
		code   string
	}{
		"cancelled": {func(t *testing.T, _ *proofRunTrace) context.Context {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			return ctx
		}, proof.CodeCancelled},
		"no builder": {func(t *testing.T, r *proofRunTrace) context.Context {
			r.env.Config.BuilderDatabaseURL = ""
			return t.Context()
		}, proof.CodeRuntime},
		"identifier": {func(t *testing.T, r *proofRunTrace) context.Context {
			r.env.ID = "invented"
			return t.Context()
		}, proof.CodeUsage},
		"held proof": {func(t *testing.T, r *proofRunTrace) context.Context {
			locks, err := proof.LockProof(r.env.Work, r.env.ID)
			require.NoError(t, err)
			t.Cleanup(locks.Close)
			return t.Context()
		}, proof.CodeLocked},
		"remote builder": {func(t *testing.T, r *proofRunTrace) context.Context {
			r.env.Config.BuilderDatabaseURL = proofRunBuilder(t, "example.invalid")
			return t.Context()
		}, proof.Code(proofdb.ErrBinding)},
	} {
		t.Run(name, func(t *testing.T) {
			r := newProofRunTrace(t)
			ctx := tc.change(t, r)
			require.Equal(t, tc.code, proof.Code(r.run(ctx, t)))
			require.Empty(t, r.calls)
		})
	}
}

func TestNewProofRunSteps_NeedsAStoredFreeze(t *testing.T) {
	r := newProofRunTrace(t)
	used := false
	require.Equal(t, proof.CodeIO, proof.Code(collectProofRun(t.Context(), r.env, newProofRunSteps(), func(context.Context, *proof.Locks, proofRunOutput) error {
		used = true
		return nil
	})))
	require.False(t, used)
	require.Empty(t, r.lock(t))
}
