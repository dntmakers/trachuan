//go:build frameworksproof

package cli

import (
	"context"
	"errors"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
)

type proofRunOutput struct {
	proof.AssembledRun
	roots proof.Roots
}

type proofRunSteps struct {
	open     func(context.Context, proof.Env, proof.VerifyOptions, *proof.Locks) (*proof.Frozen, error)
	services func(context.Context, build.Config, *proof.Frozen) (*proof.RunServices, error)
	collect  func(context.Context, proof.Env, *proof.Frozen, *proof.Locks, *proof.RunServices, *proofdb.Session) (proofRunOutput, error)
}

func newProofRunSteps() proofRunSteps {
	return proofRunSteps{open: proof.OpenFrozenLocked, services: openProofRunServices, collect: collectProofRunEvidence}
}

func collectProofRun(ctx context.Context, env proof.Env, steps proofRunSteps, use func(context.Context, *proof.Locks, proofRunOutput) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	work, builder, err := proofBuilderConfig(env.Config)
	if err != nil {
		return err
	}
	locks, err := proof.LockProof(work, env.ID)
	if err != nil {
		return err
	}
	defer locks.Close()
	output, err := steps.withSession(ctx, env, locks, work, builder)
	if err != nil {
		return err
	}
	if err = use(ctx, locks, output); err != nil {
		return err
	}
	return output.Run.Verdict()
}

func (s proofRunSteps) withSession(ctx context.Context, env proof.Env, locks *proof.Locks, work string, builder lawbuild.Config) (output proofRunOutput, result error) {
	session, err := proofdb.AcquireHeld(ctx, work, env.ID, builder, locks.ProofLock())
	if err != nil {
		return proofRunOutput{}, err
	}
	defer func() {
		if closeErr := session.Close(); closeErr != nil {
			output, result = proofRunOutput{}, errors.Join(closeErr, result)
		}
	}()
	frozen, err := s.open(ctx, env, proof.VerifyOptions{SnapshotOnly: true}, locks)
	if err != nil {
		return proofRunOutput{}, err
	}
	services, err := s.services(ctx, env.Config, frozen)
	if err != nil {
		return proofRunOutput{}, err
	}
	return s.collect(ctx, env, frozen, locks, services, session)
}

func collectProofRunEvidence(ctx context.Context, env proof.Env, frozen *proof.Frozen, locks *proof.Locks, services *proof.RunServices, session *proofdb.Session) (proofRunOutput, error) {
	database, err := newProofRunDatabase(session, env.Config, env.Table, services)
	if err != nil {
		return proofRunOutput{}, err
	}
	evidence, err := proof.CollectRun(ctx, env, frozen, locks, services, database)
	if err != nil {
		return proofRunOutput{}, err
	}
	assembled, err := proof.AssembleRun(frozen, evidence)
	if err != nil {
		return proofRunOutput{}, err
	}
	return proofRunOutput{AssembledRun: assembled, roots: frozen.Roots()}, nil
}
