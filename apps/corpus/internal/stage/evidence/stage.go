package evidence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/builderurl"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const serialization = "findings.json/2,identity.jsonl/1,changes.jsonl/1"
const treeDivergenceRecipe = "tree-transcription-divergence/1:5*min<3*max"

type Config struct {
	Build     build.Config
	Detectors []Detector
}

type Stage struct {
	cfg                Config
	queries            func(stage.Env) store.Querier
	lookup             func(context.Context, stage.Env, store.Querier, stage.Run) (artifact.Result, error)
	release            func(context.Context, stage.Env, stage.Run) (*pgxpool.Pool, func(), error)
	summary            func(*pgxpool.Pool) summarySource
	members            func(context.Context, stage.Env, stage.Run) (members, error)
	detectorReader     func() ([]detectorInput, error)
	evalCheck          func(context.Context, stage.Env, stage.Run, stage.Item, artifact.Result) ([]byte, []byte, error)
	schema3AfterMember func(string) error
}

func New(cfg Config) *Stage { return &Stage{cfg: cfg} }

func (*Stage) Name() string { return stage.EvidenceStage }

func (s *Stage) specs() []detector.Detector {
	specs := make([]detector.Detector, 0, len(s.cfg.Detectors))
	for _, d := range s.cfg.Detectors {
		specs = append(specs, d.Spec())
	}
	slices.SortFunc(specs, func(a, b detector.Detector) int { return strings.Compare(a.ID, b.ID) })
	return specs
}

func (s *Stage) Recipe(snapshot stage.Snapshot) string {
	if snapshot.GapPolicy != nil {
		if snapshot.GapPolicy.ValidateOptedIn() != nil {
			return ""
		}
		_, recipe, err := detector.GapProfilePins(snapshot.GapPolicy.Migrations[0].Mode)
		if err != nil {
			return ""
		}
		return recipe
	}
	specs := s.specs()
	registryHash := evidenceRegistryHash(snapshot)
	if snapshot.ExtractRecordContract != stage.ExtractRecordV1 {
		specs = slices.DeleteFunc(specs, func(spec detector.Detector) bool { return needsDetectorInputs(spec.ID) })
	}
	config, err := json.Marshal(specs)
	if err != nil {
		panic(fmt.Sprintf("encode evidence detectors: %v", err))
	}
	if snapshot.ExtractRecordContract == stage.ExtractRecordV1 {
		return stage.RecipeHash(stage.EvidenceStage, "2", registryHash, string(config), serialization, treeDivergenceRecipe)
	}
	return stage.RecipeHash(stage.EvidenceStage, "2", registryHash, string(config), serialization)
}

func evidenceRegistryHash(snapshot stage.Snapshot) string {
	if snapshot.ExtractRecordContract == stage.ExtractRecordV1 {
		return detector.Hash()
	}
	return detector.LegacyHash()
}

func (s *Stage) querier(env stage.Env) store.Querier {
	if s.queries != nil {
		return s.queries(env)
	}
	return store.New(env.DB)
}

func (s *Stage) lookupBuild(ctx context.Context, env stage.Env, q store.Querier, run stage.Run) (artifact.Result, error) {
	if s.lookup != nil {
		return s.lookup(ctx, env, q, run)
	}
	return build.VerifyForRun(ctx, s.cfg.Build, q, env.Artifacts, run)
}

func itemKey(run stage.Run) string { return run.Country + "/" + run.Rel }

func (s *Stage) detectorInputAuthority(snapshot stage.Snapshot) error {
	for _, d := range s.cfg.Detectors {
		if needsDetectorInputs(d.Spec().ID) {
			return detectorInputAuthority(snapshot)
		}
	}
	return nil
}

func (s *Stage) Plan(ctx context.Context, env stage.Env, run stage.Run) ([]stage.Item, error) {
	if err := s.detectorInputAuthority(run.Snapshot); err != nil {
		return nil, err
	}
	inputs, err := s.resolveInputs(ctx, env, run, true)
	var refused *inputError
	switch {
	case errors.As(err, &refused):
		return []stage.Item{{Key: itemKey(run), InputHash: stage.RecipeHash("evidence-input-refused", "1", refused.Reason)}}, nil
	case err != nil:
		return nil, err
	}
	return []stage.Item{{Key: itemKey(run), InputHash: inputs.inputHash()}}, nil
}

func itemFailure(err error) error {
	var refused *inputError
	var incomplete *IncompleteError
	if errors.As(err, &refused) || errors.As(err, &incomplete) {
		return errors.New(err.Error())
	}
	return stage.Retryable(errors.New(err.Error()))
}

func (s *Stage) Process(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (stage.Output, error) {
	if err := releasechange.RefuseUnsupportedGapPolicy(run.Snapshot.GapPolicy, 0); err != nil {
		return stage.Output{}, err
	}
	if item.Key != itemKey(run) {
		return stage.Output{}, errors.New("evidence item identity mismatch")
	}
	if err := s.detectorInputAuthority(run.Snapshot); err != nil {
		return stage.Output{}, itemFailure(err)
	}
	inputs, err := s.resolveInputs(ctx, env, run, false)
	if err != nil {
		return stage.Output{}, itemFailure(err)
	}
	decisions, err := reviewDecisions(run.Country, inputs.knowledge)
	if err != nil {
		return stage.Output{}, itemFailure(err)
	}
	pool, closePool, err := s.openRelease(ctx, env, run)
	if err != nil {
		return stage.Output{}, itemFailure(&IncompleteError{Detector: strings.Join(s.detectorIDs(), ","), Reason: "release database unavailable: " + err.Error()})
	}
	defer closePool()
	runs, err := s.runDetectors(ctx, env, run, inputs, pool)
	if err != nil {
		return stage.Output{}, itemFailure(err)
	}
	file, err := compute(computeInput{Rel: run.Rel, Bindings: inputs.bindings(run.Rel), Runs: runs, Previous: inputs.predecessor.file, Decisions: decisions})
	if err != nil {
		return stage.Output{}, itemFailure(err)
	}
	data, err := file.encode()
	if err != nil {
		return stage.Output{}, itemFailure(err)
	}
	m, err := s.loadMembers(ctx, env, run, inputs.buildRecord)
	if err != nil {
		return stage.Output{}, itemFailure(err)
	}
	result, err := env.Artifacts.Publish(ctx, stage.EvidenceStage, inputs.inputHash(), s.Recipe(run.Snapshot), func(dir string) error {
		if writeErr := os.WriteFile(filepath.Join(dir, findingsFile), data, 0600); writeErr != nil {
			return writeErr
		}
		return writeSidecars(ctx, dir, run.Rel, inputs, m, s.summaryFor(pool))
	})
	if err != nil {
		return stage.Output{}, itemFailure(fmt.Errorf("publish evidence: %w", err))
	}
	return stage.Output{Artifact: &result, State: "done"}, nil
}

func (s *Stage) detectorIDs() []string {
	ids := make([]string, 0, len(s.cfg.Detectors))
	for _, spec := range s.specs() {
		ids = append(ids, spec.ID)
	}
	return ids
}

func (s *Stage) runDetectors(ctx context.Context, env stage.Env, run stage.Run, inputs frozenInputs, pool *pgxpool.Pool) ([]detectorRun, error) {
	if err := s.detectorInputAuthority(run.Snapshot); err != nil {
		return nil, err
	}
	if len(s.cfg.Detectors) == 0 {
		return nil, nil
	}
	detectors := slices.Clone(s.cfg.Detectors)
	slices.SortFunc(detectors, func(a, b Detector) int { return strings.Compare(a.Spec().ID, b.Spec().ID) })
	ids := make([]string, 0, len(detectors))
	for i, d := range detectors {
		id := d.Spec().ID
		if id == "" || (i > 0 && ids[i-1] == id) {
			return nil, &IncompleteError{Detector: id, Reason: "detector is not uniquely named"}
		}
		ids = append(ids, id)
	}
	in := Inputs{Run: run, BuildDir: inputs.buildDir, BuildSHA256: inputs.build.SHA256, Release: pool, ArtifactDir: lazyArtifactDirs(ctx, func() store.Querier { return s.querier(env) }, env, run), detectorReader: s.detectorReader}
	in = withDetectorInputs(ctx, in)
	runs := make([]detectorRun, 0, len(detectors))
	for _, d := range detectors {
		in.ReportBytes = append([]byte(nil), inputs.reportBytes...)
		observation, detectErr := d.Detect(ctx, in)
		if detectErr != nil {
			return nil, &IncompleteError{Detector: d.Spec().ID, Reason: detectErr.Error()}
		}
		runs = append(runs, detectorRun{spec: d.Spec(), observation: observation})
	}
	return runs, nil
}

func (s *Stage) openRelease(ctx context.Context, env stage.Env, run stage.Run) (*pgxpool.Pool, func(), error) {
	if s.release != nil {
		return s.release(ctx, env, run)
	}
	db, _, err := build.EnsureForRunWithArtifact(ctx, s.cfg.Build, s.querier(env), env.Artifacts, run)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := builderurl.PoolConfig(db.URL)
	if err != nil {
		return nil, nil, errors.New("invalid release database URL")
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	return pool, pool.Close, nil
}

func (*Stage) Rows(context.Context, stage.Env, artifact.Result) (func(context.Context, pgx.Tx, int64) error, error) {
	return nil, nil
}

func (s *Stage) Resolve(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) (stage.Resolution, error) {
	if err := releasechange.RefuseUnsupportedGapPolicy(run.Snapshot.GapPolicy, 0); err != nil {
		return stage.Resolution{}, err
	}
	if item.Key != itemKey(run) {
		return stage.Resolution{}, errors.New("evidence item identity mismatch")
	}
	file, _, err := readArtifactFindings(env.Artifacts.Abs(art.Path), art.SHA256)
	if err != nil {
		return stage.Resolution{}, errors.New(err.Error())
	}
	if err = releasechange.RefuseUnsupportedGapPolicy(file.GapPolicy, file.Schema); err != nil {
		return stage.Resolution{}, err
	}
	inputs, err := s.resolveInputs(ctx, env, run, false)
	if err != nil {
		return stage.Resolution{}, err
	}
	if inputs.inputHash() != art.InputHash {
		return stage.Resolution{}, errors.New("evidence artifact does not match the run's frozen inputs")
	}
	if file.Bindings != inputs.bindings(run.Rel) {
		return stage.Resolution{}, errors.New("evidence bindings do not match the run")
	}
	if err = checkSidecars(env.Artifacts.Abs(art.Path), run.Rel, inputs); err != nil {
		return stage.Resolution{}, errors.New(err.Error())
	}
	if err = s.checkProjection(ctx, env, run, inputs, env.Artifacts.Abs(art.Path)); err != nil {
		return stage.Resolution{}, err
	}
	return stage.Resolution{}, nil
}
