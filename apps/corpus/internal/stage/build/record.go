package build

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/classify"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/corpuscompat"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type ProjectionDigest struct {
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

type BuildRecord struct {
	Version                    int                              `json:"version"`
	GapContract                *releasechange.GapProfileBinding `json:"gap_contract,omitempty"`
	Country                    string                           `json:"country"`
	Rel                        string                           `json:"rel"`
	DatabaseName               string                           `json:"database_name"`
	SchemaVersion              int                              `json:"schema_version"`
	ChangesProjection          ProjectionDigest                 `json:"changes_projection"`
	ChangesCounts              map[string]int                   `json:"changes_counts"`
	BuildInputHash             string                           `json:"build_input_hash"`
	BuildRecipeHash            string                           `json:"build_recipe_hash"`
	PredecessorRelease         string                           `json:"predecessor_release"`
	PredecessorIdentitySHA256  string                           `json:"predecessor_identity_sha256"`
	ClassificationSetSHA256    string                           `json:"classification_set_sha256,omitempty"`
	ClassificationPolicySHA256 string                           `json:"classification_policy_sha256,omitempty"`
	SourceManifestHash         string                           `json:"source_manifest_hash"`
	IdentityInventoryHash      string                           `json:"identity_inventory_hash"`
	ProvenanceSHA256           string                           `json:"provenance_sha256,omitempty"`
	CorrectionsSHA256          string                           `json:"corrections_sha256,omitempty"`
	HeadingExclusionsSHA256    string                           `json:"heading_exclusions_sha256"`
	HeadingScanSHA256          string                           `json:"heading_scan_sha256"`
	IdentityMapSHA256          string                           `json:"identity_map_sha256"`
	DevelopmentCasesSHA256     *string                          `json:"development_cases_sha256"`
	DenseRecipe                json.RawMessage                  `json:"dense_recipe"`
	ChunkRecipe                json.RawMessage                  `json:"chunk_recipe"`
	LexicalRecipe              json.RawMessage                  `json:"lexical_recipe"`
	RetrievalRecipe            json.RawMessage                  `json:"retrieval_recipe"`
	LexicalStats               json.RawMessage                  `json:"lexical_stats"`
	Taxonomy                   *TaxonomyStats                   `json:"taxonomy"`
	Summary                    SummaryStats                     `json:"summary"`
	TaxonomyVersion            string                           `json:"taxonomy_version"`
	Counts                     map[string]int64                 `json:"counts"`
	Dump                       struct {
		SHA256 string `json:"sha256"`
		Bytes  int64  `json:"bytes"`
		Format string `json:"format"`
	} `json:"dump"`
	PostgresVersion string           `json:"postgres_version"`
	PGVectorVersion string           `json:"pgvector_version"`
	LtreeVersion    string           `json:"ltree_version"`
	PgDumpVersion   string           `json:"pg_dump_version"`
	WorkerVersion   string           `json:"worker_version"`
	DurationsMS     map[string]int64 `json:"durations_ms"`
	RelationBytes   int64            `json:"relation_bytes"`
	IndexBytes      int64            `json:"index_bytes"`
	BuiltAt         time.Time        `json:"built_at"`
	classification  *classify.ClassificationSet
}

func verifyBuildArtifact(store artifact.Store, art artifact.Result, run stage.Run, cfg Config) (BuildRecord, string, error) {
	return verifyBuildArtifactContext(context.Background(), store, art, run, cfg)
}

func verifyBuildArtifactContext(ctx context.Context, store artifact.Store, art artifact.Result, run stage.Run, cfg Config) (BuildRecord, string, error) {
	if run.Snapshot.GapPolicy != nil {
		if _, err := releasechange.LoadVerifiedPredecessor(ctx, store, run); err != nil {
			return BuildRecord{}, "", fmt.Errorf("verify predecessor: %w", err)
		}
	}
	path, hash := art.Path, art.SHA256
	dir, err := artifactDirContext(ctx, store, InventoryItem{ItemKey: run.Country + "/" + run.Rel, Path: &path, ArtifactSHA256: &hash}, run.Snapshot.GapPolicy != nil)
	if err != nil {
		return BuildRecord{}, "", err
	}
	reader := buildMetadataReader{ctx: ctx, dir: dir, manifest: hash, verified: run.Snapshot.GapPolicy != nil}
	var buildData []byte
	read := func(name string, out any) error {
		data, _, e := reader.read(name, true)
		if e != nil {
			return fmt.Errorf("read %s: %w", name, e)
		}
		if name == "build.json" {
			buildData = data
			fields, objectErr := exactjson.Object(data)
			if objectErr != nil {
				return fmt.Errorf("decode build.json: %w", objectErr)
			}
			for _, key := range []string{"dense_recipe", "chunk_recipe", "lexical_recipe", "retrieval_recipe"} {
				if len(fields[key]) == 0 {
					return fmt.Errorf("missing build %s", key)
				}
			}
		}
		if e = json.Unmarshal(data, out); e != nil {
			return fmt.Errorf("decode %s: %w", name, e)
		}
		return nil
	}
	var record BuildRecord
	if err = read("build.json", &record); err != nil {
		return record, "", err
	}
	if err = validateBuildRecipes(record); err != nil {
		return record, "", err
	}
	if err = validateKnowledgeProfileWire(buildData, record.GapContract, run.Snapshot.GapPolicy != nil); err != nil {
		return record, "", err
	}
	compat, err := corpuscompat.LookupLaw(record.SchemaVersion)
	if err != nil {
		return record, "", err
	}
	if err = verifyClassificationRecord(store, run, &record); err != nil {
		return record, "", err
	}
	if record.DevelopmentCasesSHA256 == nil {
		return record, "", fmt.Errorf("build predates development fixture binding and must be rebuilt")
	}
	if err = verifyHeadingEvidence(reader, record); err != nil {
		return record, "", err
	}
	if _, ok := record.DurationsMS["total"]; !ok {
		return record, "", fmt.Errorf("build duration total missing")
	}
	for _, duration := range record.DurationsMS {
		if duration < 0 {
			return record, "", fmt.Errorf("negative build duration")
		}
	}
	if err = verifyValidityReview(reader); err != nil {
		return record, "", err
	}
	var inventory Inventory
	if err = read("inputs.json", &inventory); err != nil {
		return record, "", err
	}
	var knowledgeHash, reportHash string
	if run.Snapshot.GapPolicy != nil {
		knowledgeHash, reportHash, err = knowledgeVerifiedHashes(ctx, run.Country, run.Rel, dir, hash)
	} else {
		knowledgeHash, err = knowledgeArtifactHash(run.Country, dir, compat.KnowledgeRules)
	}
	if err != nil {
		return record, "", err
	}
	if err = verifyKnowledgeProfile(run.Snapshot, record.GapContract, knowledgeHash, reportHash); err != nil {
		return record, "", err
	}
	reportsHash, err := reportsArtifactHash(reader)
	if err != nil {
		return record, "", err
	}
	final, err := DatabaseName(run.Country, run.Rel)
	if err != nil {
		return record, "", err
	}
	recipeHash, err := New(cfg).recordRecipeHash(run.Snapshot, record.RetrievalRecipe, record.SchemaVersion, compat.KnowledgeRules, record.BuildRecipeHash)
	if err != nil {
		return record, "", err
	}
	inputHash := recordInputHashForSchema(run.Country, run.Rel, inventory, record.IdentityMapSHA256, record.ProvenanceSHA256, record.CorrectionsSHA256, *record.DevelopmentCasesSHA256, record.SchemaVersion, record.TaxonomyVersion, record.HeadingExclusionsSHA256)
	inputHash = withClassificationSet(withReports(withKnowledge(inputHash, knowledgeHash, compat.KnowledgeRules), reportsHash), run.Snapshot.ClassificationSetSHA256)
	if record.SchemaVersion >= 9 {
		lock := run.Snapshot.LockedPredecessor
		if lock == nil || lock.Release != record.PredecessorRelease || lock.IdentitySHA256 != record.PredecessorIdentitySHA256 || (run.Snapshot.PreviousReport != nil && lock.ReportSHA256 != run.Snapshot.PreviousReport.SHA256) {
			return record, "", fmt.Errorf("build predecessor differs from locked decision")
		}
		if err = validateProjectionRecord(record, run); err != nil {
			return record, "", err
		}
		inputHash = predecessorInputHash(inputHash, *lock)
	}
	inputHash = withPredecessorProof(withGapInput(inputHash, run.Snapshot), run.Snapshot)
	if record.Version != 1 || record.Country != run.Country || record.Rel != run.Rel || record.DatabaseName != final || inventory.Country != run.Country || inventory.SourceListHash != run.Snapshot.SourceListHash || record.BuildInputHash != art.InputHash || record.BuildInputHash != inputHash || *record.DevelopmentCasesSHA256 != cfg.Suite.Hashes.Development || record.BuildRecipeHash != recipeHash || record.SourceManifestHash != inventory.SourceManifestHash() || record.IdentityInventoryHash != inventory.IdentityHash() || record.Dump.Format != "custom" || record.PostgresVersion != cfg.Versions.PostgreSQLMajor || record.PGVectorVersion != cfg.Versions.PGVector || record.LtreeVersion != cfg.Versions.Ltree || record.PgDumpVersion != cfg.Versions.PgDump || record.WorkerVersion != run.Snapshot.WorkerVersion || record.BuiltAt.IsZero() {
		return record, "", fmt.Errorf("build artifact identity mismatch")
	}
	if record.Taxonomy == nil || record.Taxonomy.Nodes < 0 || record.Taxonomy.Served < 0 || record.Taxonomy.Seeds < 0 || record.Taxonomy.Overrides < 0 || record.Taxonomy.Excluded < 0 || record.Taxonomy.MissingArticles < 0 || record.Taxonomy.MissingOverrideTargets < 0 || record.Taxonomy.Inherited < 0 || record.Taxonomy.UnmatchedConsolidated < 0 || (record.Taxonomy.Inherited > 0 && record.Taxonomy.Inheritance.Status != "pass") || (record.Taxonomy.Inheritance.Status != "" && !validInheritanceGate(record.Taxonomy.Inheritance)) {
		return record, "", fmt.Errorf("invalid taxonomy stats")
	}
	if inventory.Version == 2 || record.ProvenanceSHA256 != "" {
		data, _, e := reader.read("provenance.json", true)
		if e != nil {
			return record, "", fmt.Errorf("read provenance: %w", e)
		}
		if hashBytes(data) != record.ProvenanceSHA256 {
			return record, "", fmt.Errorf("provenance hash mismatch")
		}
	}
	calibration, _, err := reader.read("calibration.json", true)
	if err != nil {
		return record, "", fmt.Errorf("read calibration: %w", err)
	}
	if err = verifyCalibration(record.RetrievalRecipe, calibration); err != nil {
		return record, "", err
	}

	dump := filepath.Join(dir, "corpus.dump")
	f, err := os.Open(dump)
	if err != nil {
		return record, "", fmt.Errorf("open dump: %w", err)
	}
	h := sha256.New()
	dumpReader := io.Reader(f)
	if run.Snapshot.GapPolicy != nil {
		dumpReader = io.LimitReader(f, (16<<30)+1)
	}
	size, copyErr := io.Copy(h, dumpReader)
	closeErr := f.Close()
	if copyErr != nil {
		return record, "", fmt.Errorf("hash dump: %w", copyErr)
	}
	if closeErr != nil {
		return record, "", fmt.Errorf("close dump: %w", closeErr)
	}
	if run.Snapshot.GapPolicy != nil && size > 16<<30 {
		return record, "", fmt.Errorf("dump exceeds proof limit")
	}
	if size != record.Dump.Bytes || fmt.Sprintf("%x", h.Sum(nil)) != record.Dump.SHA256 {
		return record, "", fmt.Errorf("dump hash or size mismatch")
	}
	return record, dump, nil
}

func validateBuildRecipes(record BuildRecord) error {
	if _, err := retrieval.DecodeDenseRecipe(record.DenseRecipe); err != nil {
		return fmt.Errorf("invalid build dense recipe: %w", err)
	}
	if !exactjson.ValidRecipe(record.ChunkRecipe) {
		return fmt.Errorf("invalid build chunk recipe")
	}
	if _, err := lexical.Decode(record.LexicalRecipe); err != nil {
		return fmt.Errorf("invalid build lexical recipe: %w", err)
	}
	if _, err := retrieval.DecodeRecipe(record.RetrievalRecipe); err != nil {
		return fmt.Errorf("invalid build retrieval recipe: %w", err)
	}
	return nil
}

func verifyCalibration(recipeJSON, calibration []byte) error {
	recipeFields, err := exactjson.Object(recipeJSON)
	if err != nil {
		return fmt.Errorf("decode retrieval recipe: %w", err)
	}
	abstention, err := exactjson.Object(recipeFields["abstention"])
	if err != nil {
		return fmt.Errorf("decode retrieval abstention: %w", err)
	}
	result, err := exactjson.Object(calibration)
	if err != nil {
		return fmt.Errorf("decode calibration: %w", err)
	}
	var status, resultStatus, hash string
	if json.Unmarshal(abstention["status"], &status) != nil && len(abstention["status"]) != 0 {
		return fmt.Errorf("decode retrieval status")
	}
	if json.Unmarshal(result["status"], &resultStatus) != nil && len(result["status"]) != 0 {
		return fmt.Errorf("decode calibration status")
	}
	if json.Unmarshal(abstention["calibration_sha256"], &hash) != nil {
		return fmt.Errorf("decode calibration hash")
	}
	var recipeThreshold, resultThreshold float64
	if hash != fmt.Sprintf("%x", sha256.Sum256(calibration)) ||
		json.Unmarshal(abstention["threshold"], &recipeThreshold) != nil ||
		json.Unmarshal(result["threshold"], &resultThreshold) != nil ||
		!exactjson.MatchesJSON(abstention["threshold"], recipeThreshold) ||
		!exactjson.MatchesJSON(result["threshold"], resultThreshold) ||
		!exactjson.EqualJSON(abstention["threshold"], result["threshold"]) {
		return fmt.Errorf("calibration hash or threshold mismatch")
	}
	if status == retrieval.StatusOldProductDevelopment && resultStatus != status {
		return fmt.Errorf("calibration status does not match the retrieval recipe")
	}
	return nil
}

func recordInputHash(country, rel string, inv Inventory, identityMap, provenanceHash, correctionsHash, developmentHash string, versions ...string) string {
	return recordInputHashForSchema(country, rel, inv, identityMap, provenanceHash, correctionsHash, developmentHash, corpusdb.SchemaVersion, versions...)
}

func recordInputHashForSchema(country, rel string, inv Inventory, identityMap, provenanceHash, correctionsHash, developmentHash string, schemaVersion int, versions ...string) string {
	exclusions := hashBytes([]byte("[]"))
	if len(versions) > 1 {
		exclusions = versions[1]
	}
	return withHeadingExclusions(withDevelopmentHash(buildHashForSchema(country, rel, inv, identityMap, provenanceHash, correctionInput{hash: correctionsHash, nonempty: correctionsHash != ""}, schemaVersion, versions...), developmentHash), exclusions)
}
