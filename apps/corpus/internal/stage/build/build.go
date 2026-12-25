package build

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/corpuscompat"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	BuilderURL, Template, PgDump, PgRestore, TempDir string
	DatabaseDiskPath                                 string
	MinFreeBeforeBytes                               uint64
	MinFreeDuringBytes                               uint64
	diskCheck                                        func(string, uint64) error
	Embedder                                         retrieval.Embedder
	Suite                                            evaluation.Suite
	Corrections                                      CorrectionsInput
	HeadingExclusions                                HeadingExclusionsInput
	Taxonomy                                         TaxonomyInput
	Knowledge                                        KnowledgeInput
	Reports                                          ReportsInput
	Now                                              func() time.Time
	Versions                                         Versions
	Calibrate                                        func(context.Context, *pgxpool.Pool, retrieval.Release) (evaluation.Calibration, error)
}

type Stage struct{ cfg Config }

func New(cfg Config) *Stage { return &Stage{cfg: cfg} }

func (s *Stage) Plan(ctx context.Context, env stage.Env, run stage.Run) ([]stage.Item, error) {
	items, _, err := s.plan(ctx, env, run)
	return items, err
}

func (s *Stage) plan(ctx context.Context, env stage.Env, run stage.Run) ([]stage.Item, map[string]verifiedFetch, error) {
	if _, err := s.cfg.Knowledge.forMode(run.Country, run.Snapshot.GapPolicy != nil); err != nil {
		return nil, nil, err
	}
	if _, err := knowledgeProfile(run.Snapshot, "", ""); err != nil {
		return nil, nil, err
	}
	if run.Snapshot.GapPolicy != nil {
		if _, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run); err != nil {
			return nil, nil, fmt.Errorf("verify predecessor: %w", err)
		}
	}
	if _, err := DatabaseName(run.Country, run.Rel); err != nil {
		return nil, nil, err
	}
	date, err := time.Parse("20060102", run.Rel[:8])
	if err != nil {
		return nil, nil, fmt.Errorf("invalid release date: %w", err)
	}
	if date.Year() == 0 {
		return nil, nil, fmt.Errorf("invalid release date")
	}
	inv, err := LoadInventory(ctx, store.New(env.DB), run, "embed")
	if err != nil {
		return nil, nil, err
	}
	if err = reconcileMembership(inv); err != nil {
		return nil, nil, err
	}
	for _, item := range inv.Items {
		if item.State != "done" && item.State != "gap" {
			return nil, nil, fmt.Errorf("predecessor %s is %s", item.Stage, item.State)
		}
	}
	mapping, err := s.cfg.Suite.PinnedMap()
	if err != nil {
		return nil, nil, fmt.Errorf("verify identity map: %w", err)
	}
	identities, verified, err := identityInventoryWithFetch(inv, env.Artifacts, mapping.EvidenceAnchors(), identityConcurrency, readIdentityFetch)
	if err != nil {
		return nil, nil, fmt.Errorf("load identity inventory: %w", err)
	}
	if _, err = s.validateMappings(identities); err != nil {
		return nil, nil, err
	}
	_, correction, err := s.cfg.Corrections.pinned()
	if err != nil {
		return nil, nil, fmt.Errorf("verify corrections: %w", err)
	}
	if err = s.cfg.Taxonomy.pinned(); err != nil {
		return nil, nil, fmt.Errorf("verify taxonomy: %w", err)
	}
	if _, _, err = s.cfg.HeadingExclusions.pinned(); err != nil {
		return nil, nil, fmt.Errorf("verify heading exclusions: %w", err)
	}
	hash := s.frozenInputHash(run, inv, correction)
	return []stage.Item{{Key: run.Country + "/" + run.Rel, InputHash: hash}}, verified, nil
}

func buildInputHash(country, rel, manifest, identityMap string) string {
	return stage.RecipeHash("build-input", "2", country, rel, manifest, strconv.Itoa(corpusdb.SchemaVersion), identityMap)
}

type correctionInput struct {
	hash     string
	nonempty bool
}

func inventoryInputHash(country, rel string, inv Inventory, identityMap string, corrections ...correctionInput) string {
	c := correctionInput{hash: hashBytes([]byte("[]"))}
	if len(corrections) > 0 {
		c = corrections[0]
	}
	return buildHash(country, rel, inv, identityMap, provenanceInputHash(inv), c)
}
func buildHash(country, rel string, inv Inventory, identityMap, provenance string, c correctionInput, versions ...string) string {
	return buildHashForSchema(country, rel, inv, identityMap, provenance, c, corpusdb.SchemaVersion, versions...)
}

func buildHashForSchema(country, rel string, inv Inventory, identityMap, provenance string, c correctionInput, schemaVersion int, versions ...string) string {
	args := []string{country, rel, inv.SourceManifestHash(), strconv.Itoa(schemaVersion), identityMap}
	if inv.Version == 2 {
		version := ""
		if len(versions) > 0 {
			version = versions[0]
		}
		args = append(args, provenance, c.hash, version)
		return stage.RecipeHash("build-input", "4", args...)
	}
	if c.nonempty {
		args = append(args, c.hash)
	}
	if provenance != "" {
		args = append(args, provenance)
	}
	return stage.RecipeHash("build-input", "2", args...)
}

func (s *Stage) validateMappings(identities evaluation.IdentityInventory) (evaluation.ValidationReport, error) {
	mapping, err := s.cfg.Suite.PinnedMap()
	if err != nil {
		return nil, fmt.Errorf("verify identity map: %w", err)
	}
	report, err := mapping.Validate(append(append([]evaluation.Case{}, s.cfg.Suite.Legacy...), s.cfg.Suite.Development...), s.cfg.Suite.Hashes.Legacy, identities)
	if err != nil {
		return nil, fmt.Errorf("validate identity map: %w", err)
	}
	return report, nil
}

func (s *Stage) inputHash(country, rel string, inv Inventory, correction correctionInput) string {
	_, exclusions, err := s.cfg.HeadingExclusions.pinned()
	if err != nil {
		return ""
	}
	compat, err := corpuscompat.LookupLaw(corpusdb.SchemaVersion)
	if err != nil {
		return ""
	}
	return withReports(withKnowledge(withHeadingExclusions(withDevelopmentHash(buildHash(country, rel, inv, s.cfg.Suite.Hashes.IdentityMap, provenanceInputHash(inv), correction, s.cfg.Taxonomy.version), s.cfg.Suite.Hashes.Development), exclusions), s.cfg.Knowledge.hash, compat.KnowledgeRules), s.cfg.Reports.hash)
}

func withHeadingExclusions(input, exclusions string) string {
	return stage.RecipeHash("build-heading-exclusions", "1", input, exclusions)
}

func withDevelopmentHash(inputHash, development string) string {
	return stage.RecipeHash("build-input", "4", inputHash, development)
}

func provenanceInputHash(inv Inventory) string {
	if inv.Version != 2 && len(inv.Provenance.DetailTimes) == 0 {
		return ""
	}
	return hashJSON(inv.Provenance)
}
