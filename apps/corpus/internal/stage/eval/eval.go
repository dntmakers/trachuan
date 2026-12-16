package eval

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/classify"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	Build    build.Config
	Suite    evaluation.Suite
	Embedder retrieval.Embedder
	Previous string
}

type Stage struct {
	cfg      Config
	lookup   func(context.Context, stage.Env, stage.Run) (artifact.Result, error)
	ensure   func(context.Context, stage.Env, stage.Run) (build.Database, artifact.Result, error)
	evaluate func(context.Context, stage.Env, stage.Run, build.Database, artifact.Result, evaluation.Options) (evaluation.Report, evaluation.Cache, error)
}

func New(cfg Config) *Stage { return &Stage{cfg: cfg} }

func (*Stage) Name() string { return "eval" }

func (s *Stage) Recipe(snapshot stage.Snapshot) string {
	base := stage.RecipeHash("eval", evaluation.ScorerVersion, "legacy-matcher/2", "product-matcher/1", "recall,mrr,current-law-precision,abstention,evidence,ann/1", strings.Join(s.cfg.Suite.Rejections, "\x00"), "diacritics_required:Vui lòng nhập câu hỏi tiếng Việt có dấu hoặc số hiệu văn bản.", "cache/1:200:100", "nearest-rank", "gates:0.99;targets:recall20=0.90,mrr8=0.66,recall8=0.90,abstention-balanced=0.85;nonregression:recall20,mrr8,abstention-balanced", "compact/1", "corpus-text-counts/1", "filter-gate/1", "inheritance-gate/2", "warning-cases/1", "report-cutover/5", "revision-values/2")
	if snapshot.ClassificationSetSHA256 != "" {
		base = stage.RecipeHash("eval-classification-gate", "2", base, classify.ClassificationFloorsHash())
	}
	if snapshot.GapPolicy != nil {
		return stage.RecipeHash("eval-gap-inventory", "1", base)
	}
	return base
}

func dateForRun(run stage.Run) (time.Time, error) {
	if len(run.Rel) < 8 {
		return time.Time{}, fmt.Errorf("invalid release date")
	}
	d, err := time.Parse("20060102", run.Rel[:8])
	if err != nil {
		return time.Time{}, fmt.Errorf("parse release date: %w", err)
	}
	return d, nil
}
func (s *Stage) inputHash(art artifact.Result, run stage.Run) (string, error) {
	return s.inputHashWithPrevious(art, run, nil, false)
}

func (s *Stage) inputHashWithPrevious(art artifact.Result, run stage.Run, previousBytes []byte, frozen bool) (string, error) {
	d, err := dateForRun(run)
	if err != nil {
		return "", err
	}
	previous := ""
	if decision := run.Snapshot.PreviousReport; decision != nil {
		previous = decision.SHA256
	} else if s.cfg.Previous != "" {
		b := previousBytes
		if !frozen {
			var e error
			b, e = os.ReadFile(s.cfg.Previous)
			if e != nil {
				return "", fmt.Errorf("read previous report: %w", e)
			}
		}
		previous = fmt.Sprintf("%x", sha256.Sum256(b))
	}
	h := s.cfg.Suite.Hashes
	return stage.RecipeHash("eval-input", "2", art.SHA256, h.Legacy, h.OldProduct, h.IdentityMap, h.ValidityCases, h.Development, s.cfg.Suite.WarningHash, previous, d.Format("2006-01-02"), "exact,ann"), nil
}

func (s *Stage) Plan(ctx context.Context, env stage.Env, run stage.Run) ([]stage.Item, error) {
	art, err := s.lookupBuild(ctx, env, run)
	if err != nil {
		return nil, err
	}
	hash, err := s.inputHash(art, run)
	if err != nil {
		return nil, err
	}
	if run.Snapshot.GapPolicy != nil {
		inventory, inventoryErr := upstreamInventory(ctx, env, run)
		if inventoryErr != nil {
			return nil, inventoryErr
		}
		hash = stage.RecipeHash("eval-gap-input", "1", hash, inventoryHash(inventory))
	}
	return []stage.Item{{Key: run.Country + "/" + run.Rel, InputHash: hash}}, nil
}

func (s *Stage) Evaluate(ctx context.Context, env stage.Env, run stage.Run, opts evaluation.Options) (evaluation.Report, evaluation.Cache, error) {
	db, art, err := s.ensureBuild(ctx, env, run)
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("ensure build: %w", err)
	}
	opts.PreviousReport = s.cfg.Previous
	opts.PreviousReportBytes = nil
	return s.runBuild(ctx, env, run, db, art, opts)
}

func (s *Stage) runBuild(ctx context.Context, env stage.Env, run stage.Run, db build.Database, art artifact.Result, opts evaluation.Options) (evaluation.Report, evaluation.Cache, error) {
	if s.evaluate != nil {
		return s.evaluate(ctx, env, run, db, art, opts)
	}
	return s.evaluateBuild(ctx, env, run, db, art, opts)
}

func (s *Stage) evaluateBuild(ctx context.Context, env stage.Env, run stage.Run, db build.Database, art artifact.Result, opts evaluation.Options) (evaluation.Report, evaluation.Cache, error) {
	date, err := dateForRun(run)
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, err
	}
	pool, err := pgxpool.New(ctx, db.URL)
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("open corpus database: %w", err)
	}
	defer pool.Close()
	engine, err := retrieval.Open(ctx, pool, s.cfg.Embedder, retrieval.Options{Profile: "evaluation", Now: func() time.Time { return date }})
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("open retrieval: %w", evaluation.OfflineError(err))
	}
	calibration := db.Record.CalibrationJSON()
	if len(calibration) == 0 {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("verified calibration missing")
	}
	if db.Record.IdentityMapSHA256 != s.cfg.Suite.Hashes.IdentityMap {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("identity map differs from build input")
	}
	inv, err := build.LoadInventory(ctx, store.New(env.DB), run, "relate")
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("load evaluation inventory: %w", err)
	}
	suite := s.cfg.Suite
	suite.WarningCases, err = suite.PinnedWarningCases(run.Country)
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("verify warning cases: %w", err)
	}
	opts.WarningScope = func(ctx context.Context, target, carrier string) (bool, error) {
		return warningScope(ctx, pool, target, carrier)
	}
	opts.WarningResults, err = bindBuildWarnings(env.Artifacts.Abs(art.Path), run.Country, suite.WarningCases)
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("bind warning cases: %w", err)
	}
	suite.Map, err = suite.PinnedMap()
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("verify identity map: %w", err)
	}
	identities, err := build.IdentityInventory(inv, env.Artifacts, suite.Map.EvidenceAnchors())
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("verify evaluation inventory: %w", err)
	}
	suite.ValidityCases, err = suite.PinnedValidityCases()
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("verify validity cases: %w", err)
	}
	var numbers []string
	for _, c := range suite.ValidityCases {
		numbers = append(numbers, retrieval.NormalizeNumber(c.Number))
	}
	identityRows, err := pool.Query(ctx, `SELECT key, number_norm, COALESCE(issue_date::text, '') FROM document WHERE number_norm = ANY($1::text[])`, numbers)
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("resolve validity cases: %w", err)
	}
	var validityDocuments []evaluation.ValidityDocument
	for identityRows.Next() {
		var d evaluation.ValidityDocument
		if err = identityRows.Scan(&d.Key, &d.Number, &d.IssueDate); err != nil {
			identityRows.Close()
			return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("scan validity identity: %w", err)
		}
		validityDocuments = append(validityDocuments, d)
	}
	err = identityRows.Err()
	identityRows.Close()
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("read validity identities: %w", err)
	}
	evaluation.ResolveValidityCases(suite.ValidityCases, validityDocuments)
	mapping, err := suite.Map.Validate(append(append([]evaluation.Case{}, suite.Legacy...), suite.Development...), suite.Hashes.Legacy, identities)
	if err != nil {
		return evaluation.Report{}, evaluation.Cache{}, fmt.Errorf("validate evaluation mapping: %w", err)
	}
	opts.Mapping = mapping
	opts.EvaluationDate = retrieval.Date{Year: date.Year(), Month: date.Month(), Day: date.Day()}
	opts.BuildArtifactSHA256 = art.SHA256
	opts.DumpSHA256 = db.Record.Dump.SHA256
	opts.DatabaseInstanceKind = db.Instance
	opts.Calibration = calibration
	opts.Software = map[string]string{"postgresql": db.Record.PostgresVersion, "pgvector": db.Record.PGVectorVersion, "ltree": db.Record.LtreeVersion, "pg_dump": db.Record.PgDumpVersion, "worker": db.Record.WorkerVersion}
	report, cache, err := evaluation.Run(ctx, engine, suite, opts)
	if err != nil {
		return report, cache, fmt.Errorf("run evaluation: %w", err)
	}
	if err = evaluateTaxonomy(ctx, pool, env.Artifacts, run, db.Record, &report); err != nil {
		return report, cache, err
	}
	if err = readDocumentCounts(ctx, pool, &report); err != nil {
		return report, cache, err
	}
	for _, c := range suite.ValidityCases {
		if c.Resolution != "" {
			report.ValidityAdjudicated.NotEvaluated = append(report.ValidityAdjudicated.NotEvaluated, c.Number+": "+c.Resolution)
		}
	}
	return report, cache, nil
}

func (s *Stage) Process(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (stage.Output, error) {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Minute)
	defer cancel()
	if item.Key != run.Country+"/"+run.Rel {
		return stage.Output{}, fmt.Errorf("evaluation item identity mismatch")
	}
	db, art, err := s.ensureBuild(ctx, env, run)
	if err != nil {
		return stage.Output{}, fmt.Errorf("ensure build: %w", err)
	}
	previous, err := s.stagePrevious(env, run)
	if err != nil {
		return stage.Output{}, err
	}
	if err = s.checkFrozenInput(ctx, env, run, item, art, previous); err != nil {
		return stage.Output{}, err
	}
	report, cache, err := s.runBuild(ctx, env, run, db, art, evaluation.Options{PreviousReportBytes: previous})
	if err != nil {
		return stage.Output{}, err
	}
	inventory, err := s.frozenInventory(ctx, env, run, item, art, report)
	if err != nil {
		return stage.Output{}, err
	}
	result, err := env.Artifacts.Publish(ctx, s.Name(), item.InputHash, s.Recipe(run.Snapshot), func(dir string) error {
		if inventory != nil {
			if writeErr := os.WriteFile(filepath.Join(dir, gapInventoryFile), inventory, 0600); writeErr != nil {
				return writeErr
			}
		}
		if e := report.WriteFiles(dir); e != nil {
			return e
		}
		if inventory != nil {
			info, statErr := os.Stat(filepath.Join(dir, "report.json"))
			if statErr != nil || info.Size() > gapInventoryLimit {
				return fmt.Errorf("evaluation report exceeds proof size limit")
			}
		}
		return cache.WriteFiles(dir)
	})
	if err != nil {
		return stage.Output{}, fmt.Errorf("publish evaluation: %w", err)
	}
	return stage.Output{Artifact: &result, State: "done"}, nil
}

func (*Stage) Rows(context.Context, stage.Env, artifact.Result) (func(context.Context, pgx.Tx, int64) error, error) {
	return nil, nil
}

func (s *Stage) Resolve(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) (stage.Resolution, error) {
	if item.Key != run.Country+"/"+run.Rel || item.InputHash != art.InputHash {
		return stage.Resolution{}, fmt.Errorf("evaluation item identity mismatch")
	}
	var data []byte
	var err error
	if run.Snapshot.GapPolicy == nil {
		var sum string
		sum, err = artifact.Verify(env.Artifacts.Abs(art.Path))
		if err != nil || sum != art.SHA256 {
			return stage.Resolution{}, fmt.Errorf("invalid evaluation artifact")
		}
		data, err = artifact.ReadVerifiedFile(env.Artifacts.Abs(art.Path), "report.json", art.SHA256, 256<<20)
	} else {
		data, err = ReadVerifiedMemberContext(ctx, env.Artifacts.Abs(art.Path), art.SHA256, "report.json")
	}
	if err != nil {
		return stage.Resolution{}, fmt.Errorf("read report: %w", err)
	}
	r, err := evaluation.DecodeReport(data)
	if err != nil {
		return stage.Resolution{}, err
	}
	if r.Status != "complete" || r.Country != run.Country || r.Rel != run.Rel || r.ReleaseEligible {
		return stage.Resolution{}, fmt.Errorf("invalid evaluation report")
	}
	if err = checkDecision(run.Snapshot.PreviousReport, r); err != nil {
		return stage.Resolution{}, err
	}
	if run.Snapshot.GapPolicy == nil {
		return stage.Resolution{Gaps: reportGaps(r)}, nil
	}
	return s.resolveGapInventory(ctx, env, run, item, art, r)
}

func (s *Stage) stagePrevious(env stage.Env, run stage.Run) ([]byte, error) {
	decision := run.Snapshot.PreviousReport
	if decision == nil {
		if s.cfg.Previous == "" {
			return nil, nil
		}
		return os.ReadFile(s.cfg.Previous)
	}
	if decision.None() {
		return nil, nil
	}
	path := filepath.Join(env.Artifacts.Abs(decision.Path), stage.PreviousReportFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read frozen previous report: %w", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != decision.SHA256 {
		return nil, fmt.Errorf("frozen previous report SHA-256 differs from the run's decision")
	}
	return data, nil
}

func checkDecision(decision *stage.PreviousReport, r evaluation.Report) error {
	if decision == nil {
		return nil
	}
	compared, err := r.ComparedRelease()
	if err != nil {
		return fmt.Errorf("evaluation report does not match the previous report decision: %v", err)
	}
	if decision.None() {
		if compared != nil {
			return fmt.Errorf("evaluation report names previous release %s, previous report decision is none", compared.Rel)
		}
		return nil
	}
	if compared == nil || compared.ReportSHA256 != decision.SHA256 {
		return fmt.Errorf("evaluation report does not match the previous report decision %s", decision.SHA256)
	}
	return nil
}

func reportGaps(r evaluation.Report) []stage.Gap {
	var gaps []stage.Gap
	for _, f := range r.Floors {
		if f.Status == "fail" || f.Status == "unavailable" {
			gaps = append(gaps, stage.Gap{Kind: "eval_floor_failed", Detail: strings.Join([]string{string(f.Mode), f.Name}, ":")})
		}
	}
	for _, f := range r.Cohorts["development"].Floors {
		if f.Status == "fail" || f.Status == "unavailable" {
			gaps = append(gaps, stage.Gap{Kind: "eval_floor_failed", Detail: strings.Join([]string{"development", string(f.Mode), f.Name}, ":")})
		}
	}
	for _, v := range r.Rejections {
		if !v.Passed {
			gaps = append(gaps, stage.Gap{Kind: "eval_rejection_failed", Detail: v.CaseID})
		}
	}
	return gaps
}

func (s *Stage) checkInputHash(art artifact.Result, run stage.Run, expected string) error {
	hash, err := s.inputHash(art, run)
	if err != nil {
		return fmt.Errorf("compute evaluation input hash: %w", err)
	}
	if hash != expected {
		return fmt.Errorf("evaluation input mismatch")
	}
	return nil
}

func (s *Stage) lookupBuild(ctx context.Context, env stage.Env, run stage.Run) (artifact.Result, error) {
	if s.lookup != nil {
		return s.lookup(ctx, env, run)
	}
	return build.VerifyForRun(ctx, s.cfg.Build, store.New(env.DB), env.Artifacts, run)
}
func (s *Stage) ensureBuild(ctx context.Context, env stage.Env, run stage.Run) (build.Database, artifact.Result, error) {
	if s.ensure != nil {
		return s.ensure(ctx, env, run)
	}
	return build.EnsureForRunWithArtifact(ctx, s.cfg.Build, store.New(env.DB), env.Artifacts, run)
}
