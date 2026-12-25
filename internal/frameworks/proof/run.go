//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"maps"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/serve"
)

type useReplay func(context.Context, *serve.Engine, ReleaseReplay) error

type runCollector struct {
	replay func(ctx context.Context, release ReplayRelease, runtime map[string]string, use useReplay) error
	parity func(ctx context.Context, pool string, cases []build.GoldenCase, two, four ParitySide) (GateResult, error)
	retain func(ctx context.Context, engine evaluate.Searcher, in RetentionInput) ([]RetentionRow, error)
}

type runReplays struct {
	stored    map[string]ReleaseReplay
	parity    []GateResult
	retention []RetentionRow
}

func CollectRun(ctx context.Context, env Env, f *Frozen, locks *Locks, services *RunServices, db RunDatabase) (RunEvidence, error) {
	pairs, err := BuildPairs(ctx, env, f, locks, services, db)
	if err != nil {
		return RunEvidence{}, err
	}
	collector := runCollector{
		replay: func(ctx context.Context, release ReplayRelease, runtime map[string]string, use useReplay) error {
			return db.Restore(ctx, release.Binding.Rel, release.Dump, func(ctx context.Context, restored RestoredDatabase) error {
				return ReplayRestored(ctx, restored, env.table(), release, runtime, use)
			})
		},
		parity: FreeOnlyParity,
		retain: CollectRetention,
	}
	return collector.collect(ctx, f, pairs)
}

func (c runCollector) collect(ctx context.Context, f *Frozen, pairs []BuiltPair) (RunEvidence, error) {
	releases, err := ReplayReleases(f, pairs)
	if err != nil {
		return RunEvidence{}, err
	}
	runtime, err := builtRuntime(pairs)
	if err != nil {
		return RunEvidence{}, err
	}
	collected := runReplays{stored: map[string]ReleaseReplay{}}
	built := len(releases) - 2*len(pairs)
	for _, release := range releases[:built] {
		if err = c.replay(ctx, release, runtime, collected.keep); err != nil {
			return RunEvidence{}, err
		}
	}
	for i, pair := range pairs {
		if err = c.replayPair(ctx, pair, releases[built+2*i], releases[built+2*i+1], runtime, &collected); err != nil {
			return RunEvidence{}, err
		}
	}
	return collected.evidence(f, pairs, releases)
}

func (c runCollector) replayPair(ctx context.Context, pair BuiltPair, baseline, trial ReplayRelease, runtime map[string]string, collected *runReplays) error {
	return c.replay(ctx, baseline, runtime, func(ctx context.Context, two *serve.Engine, before ReleaseReplay) error {
		if err := collected.keep(ctx, two, before); err != nil {
			return err
		}
		return c.replay(ctx, trial, runtime, func(ctx context.Context, four *serve.Engine, after ReleaseReplay) error {
			if err := collected.keep(ctx, four, after); err != nil {
				return err
			}
			rows, err := c.retain(ctx, four, retentionInputOf(after))
			if err != nil {
				return err
			}
			gate, err := c.parity(ctx, pair.Pool, trial.Cases,
				ParitySide{Engine: two, Vectors: before.Vectors, Public: pair.Baseline.Run.Public},
				ParitySide{Engine: four, Vectors: after.Vectors, Public: pair.Trial.Run.Public})
			if err != nil {
				return err
			}
			collected.retention = append(collected.retention, rows...)
			collected.parity = append(collected.parity, gate)
			return nil
		})
	})
}

func (r *runReplays) keep(_ context.Context, _ *serve.Engine, replay ReleaseReplay) error {
	rel := replay.Release.Binding.Rel
	if _, repeated := r.stored[rel]; repeated {
		return fail(CodeInternal, errors.New("a release was replayed twice"))
	}
	r.stored[rel] = replay
	return nil
}

func (r *runReplays) evidence(f *Frozen, pairs []BuiltPair, releases []ReplayRelease) (RunEvidence, error) {
	evidence := RunEvidence{Pairs: pairs, Releases: releases, Retention: r.retention}
	replays := make([]ReleaseReplay, 0, len(releases))
	logs := make(map[string]*VectorLog, len(releases))
	for _, release := range releases {
		replay, ok := r.stored[release.Binding.Rel]
		if !ok {
			return RunEvidence{}, fail(CodeInternal, errors.New("a release was not replayed"))
		}
		rows, err := NewOutcomeRows(release, replay.Scored)
		if err != nil {
			return RunEvidence{}, err
		}
		evidence.Outcomes = append(evidence.Outcomes, rows...)
		evidence.Pools = append(evidence.Pools, replay.Pool)
		logs[release.Binding.Rel] = replay.Vectors
		replays = append(replays, replay)
	}
	var err error
	if evidence.Vectors, err = CollectVectorRows(releases, logs); err != nil {
		return RunEvidence{}, err
	}
	if evidence.Comparisons, err = compareRun(f, pairs); err != nil {
		return RunEvidence{}, err
	}
	if evidence.Gates, err = runGates(f, replays, evidence, r.parity); err != nil {
		return RunEvidence{}, err
	}
	return evidence, nil
}

func builtRuntime(pairs []BuiltPair) (map[string]string, error) {
	var runtime map[string]string
	for _, pair := range pairs {
		for _, built := range []BuiltRelease{pair.Baseline, pair.Trial} {
			if runtime == nil {
				runtime = built.Run.LexicalRuntime
			}
			if len(runtime) == 0 || !maps.Equal(runtime, built.Run.LexicalRuntime) {
				return nil, fail(CodeBuild, errors.New("built releases name different lexical runtimes"))
			}
		}
	}
	return runtime, nil
}

func retentionInputOf(replay ReleaseReplay) RetentionInput {
	release := replay.Release
	return RetentionInput{Release: release.Binding.Rel, Report: release.Report, Cases: release.Cases, Scored: replay.Scored}
}

func compareRun(f *Frozen, pairs []BuiltPair) ([]ComparisonRow, error) {
	signed := f.Evidence[f.Baseline.Active.Rel]
	pools := make([]ComparisonPool, 0, len(pairs))
	for _, pair := range pairs {
		pools = append(pools, ComparisonPool{Name: pair.Pool, Baseline: comparedRelease(pair.Baseline), Trial: comparedRelease(pair.Trial), Sidecar: pair.Trial.Run.Sidecar})
	}
	return CompareReleases(f, build.ProofComparedRelease{Report: signed.ReportRaw, Golden: signed.Golden, Cases: signed.Cases}, pools)
}

func comparedRelease(built BuiltRelease) build.ProofComparedRelease {
	return build.ProofComparedRelease{Report: built.Run.ReportRaw, Golden: built.Run.Golden, Cases: built.Run.Cases}
}
