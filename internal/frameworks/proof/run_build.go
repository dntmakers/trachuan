//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"reflect"

	"danny.vn/trachuan/internal/frameworks/build"
)

type pairBuilder struct {
	run  func(ctx context.Context, rel string, trial bool) error
	read func(ctx context.Context, rel string) (build.ProofBuiltRun, error)
}

func BuildPairs(ctx context.Context, env Env, f *Frozen, locks *Locks, services *RunServices, db RunDatabase) ([]BuiltPair, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f == nil || services == nil || services.proof != f.ID || db == nil {
		return nil, fail(CodeInternal, errors.New("pair build dependencies unavailable"))
	}
	work, err := build.ProofWorkDir(env.Work)
	if err != nil {
		return nil, err
	}
	if configured, configErr := filepath.EvalSymlinks(env.Config.WorkDir); configErr != nil || configured != work {
		return nil, fail(CodeInternal, errors.New("build configuration names another work directory"))
	}
	if err = locks.verifyProof(work, f.ID); err != nil {
		return nil, err
	}
	options := env.buildOptions(ctx)
	builder := pairBuilder{
		run: func(ctx context.Context, rel string, trial bool) error {
			lock := locks.ReleaseLock(rel)
			if lock == nil {
				return fail(CodeInternal, errors.New("release lock is not held"))
			}
			runOptions := options
			runOptions.TrialRetrieval4 = trial
			return build.ProofRun(ctx, rel, lock, services.documents, db, runOptions, db.OpenCalibration)
		},
		read: func(ctx context.Context, rel string) (build.ProofBuiltRun, error) {
			return build.ReadProofBuiltRun(ctx, filepath.Join(work, rel), rel, options)
		},
	}
	return builder.build(ctx, f)
}

func (b pairBuilder) build(ctx context.Context, f *Frozen) ([]BuiltPair, error) {
	pairs := make([]BuiltPair, 0, len(f.Pools))
	for _, pool := range f.Pools {
		baseline, err := b.release(ctx, f, pool.Name, RoleBaseline, pool.Baseline, f.Recipes[pool.Name].Baseline)
		if err != nil {
			return nil, err
		}
		trial, err := b.release(ctx, f, pool.Name, RoleTrial, pool.Trial, f.Recipes[pool.Name].Trial)
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, BuiltPair{Pool: pool.Name, Baseline: baseline, Trial: trial})
	}
	return pairs, nil
}

func (b pairBuilder) release(ctx context.Context, f *Frozen, pool string, role ReleaseRole, frozen FrozenPoolRelease, recipes FrozenModeRecipes) (BuiltRelease, error) {
	if err := ctx.Err(); err != nil {
		return BuiltRelease{}, err
	}
	if err := b.run(ctx, frozen.Rel, role == RoleTrial); err != nil {
		return BuiltRelease{}, buildFailure(ctx, err)
	}
	run, err := b.read(ctx, frozen.Rel)
	if err != nil {
		return BuiltRelease{}, buildFailure(ctx, err)
	}
	if difference := frozenDifference(run, f.Baseline.Active, f.Baseline.Pools[pool], role, frozen, recipes); difference != "" {
		return BuiltRelease{}, fail(CodeBuild, errors.New("built release differs from the freeze: "+difference))
	}
	return BuiltRelease{Role: role, Pool: pool, Run: run}, nil
}

func buildFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errors.Join(ctx.Err(), err)
	}
	return StepFailure(CodeBuild, err)
}

func frozenDifference(run build.ProofBuiltRun, active FrozenActiveBaseline, inputs FrozenPoolInputs, role ReleaseRole, frozen FrozenPoolRelease, recipes FrozenModeRecipes) string {
	proofMode := ""
	if role == RoleBaseline {
		proofMode = build.ProofBaselineMode
	}
	previous := build.DownstreamPrevious{Rel: active.Rel, ManifestSHA256: active.ManifestSHA256, IdentitySHA256: active.Identity.SHA256}
	writer, err := build.ProofWriterPair()
	if err != nil {
		return "writer pair"
	}
	calibrated := func(record *build.CalibrationRecord) bool {
		return record != nil && record.QueryEmbedderRecipeSHA256 == writer.QueryHash && record.CaseFileSHA256 == inputs.Golden.SHA256
	}
	for _, check := range []struct {
		name string
		same bool
	}{
		{"release", run.Release == frozen.Rel},
		{"mode", run.Mode == frozen.Mode && run.ProofMode == proofMode},
		{"snapshot", memberOf(run.Manifests["snapshot"]).SHA256 == frozen.SnapshotSHA256},
		{"step recipes", maps.EqualFunc(run.Recipes, recipes.Steps, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) })},
		{"retrieval draft", bytes.Equal(run.RetrievalDraft, recipes.RetrievalDraft)},
		{"calibration policy", reflect.DeepEqual(run.CalibrationPolicy, recipes.CalibrationPolicy)},
		{"public calibration", calibrated(&run.Public)},
		{"entitled calibration", (run.Entitled != nil) == (recipes.CalibrationPolicy.EntitledEngineSHA256 != nil) && (run.Entitled == nil || calibrated(run.Entitled))},
		{"case file", run.CaseFileSHA256 == inputs.Golden.SHA256},
		{"mapped cases", run.MappedCasesSHA256 == inputs.MappedCasesSHA256},
		{"case counts", reflect.DeepEqual(run.CaseCounts, inputs.CaseCounts)},
		{"predecessor", run.Previous != nil && *run.Previous == previous},
		{"predecessor report", run.Report.Previous != nil && run.Report.Previous.Rel == active.Rel && run.Report.Previous.ReportSHA256 == active.Report.SHA256},
	} {
		if !check.same {
			return check.name
		}
	}
	return ""
}
