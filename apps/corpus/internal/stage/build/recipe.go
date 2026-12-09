package build

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"danny.vn/trachuan/apps/corpus/internal/stage/chunk/normalizer"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type buildRecipe struct {
	SchemaVersion              int    `json:"schema_version"`
	SchemaSHA256               string `json:"schema_sha256"`
	HeadingProjection          int    `json:"heading_projection"`
	ChunkRecipeHash            string `json:"chunk_recipe_hash"`
	DocumentRecipeHash         string `json:"document_recipe_hash"`
	QueryRecipeHash            string `json:"query_recipe_hash"`
	LexicalRecipeHash          string `json:"lexical_recipe_hash"`
	RetrievalPolicyHash        string `json:"retrieval_policy_hash"`
	NormalizerVersion          string `json:"normalizer_version"`
	LabelNormalizer            string `json:"label_normalizer"`
	NumberNormalizationVersion string `json:"number_normalization_version"`
	StatusCodesSHA256          string `json:"status_codes_sha256"`
	ValidityRulesVersion       string `json:"validity_rules_version"`
	CalibrationPolicy          string `json:"calibration_policy"`
	LegacyCasesSHA256          string `json:"legacy_cases_sha256"`
	DevelopmentCasesSHA256     string `json:"development_cases_sha256"`
	PostgreSQLMajor            string `json:"postgresql_major"`
	PGVectorVersion            string `json:"pgvector_version"`
	LtreeVersion               string `json:"ltree_version"`
	PgDumpVersion              string `json:"pg_dump_version"`
	PgRestoreVersion           string `json:"pg_restore_version"`
}

func (r buildRecipe) hash() string { return r.hashVersion("corpus/8") }

func (r buildRecipe) hashVersion(version string) string {
	b, _ := json.Marshal(r)
	return stage.RecipeHash("build", version, string(b))
}

type Versions struct {
	PostgreSQLMajor, PGVector, Ltree, PgDump, PgRestore string
}

func (*Stage) Name() string { return "build" }

func (s *Stage) Recipe(snapshot stage.Snapshot) string {
	return s.recipeForRetrieval(snapshot, retrieval.Recipe4())
}

func (s *Stage) recipeForRetrieval(snapshot stage.Snapshot, policy retrieval.Recipe) string {
	return s.recipeForSchema(snapshot, policy, corpusdb.SchemaVersion)
}

func (s *Stage) recipeForSchema(snapshot stage.Snapshot, policy retrieval.Recipe, schemaVersion int) string {
	schema, err := corpusdb.SchemaSHA256(embedding.DocumentRecipe1().Dimensions)
	if err != nil {
		return ""
	}
	validity := validityRulesVersion
	if schemaVersion == 8 {
		schema, validity = "46fd4c494fb4774456d05dadad3c3da03c5df4deadaee59674b4e22725ade66c", "validity/4"
	}
	return s.recipeForSchemaInputs(snapshot, policy, schemaVersion, schema, validity)
}

func (s *Stage) recipeForSchemaInputs(snapshot stage.Snapshot, policy retrieval.Recipe, schemaVersion int, schema, validity string) string {
	sources, err := source.Parse(snapshot.SourceList)
	if err != nil {
		return ""
	}
	status, err := json.Marshal(sources.StatusCodes)
	if err != nil {
		return ""
	}
	r := buildRecipe{SchemaVersion: schemaVersion, SchemaSHA256: schema, HeadingProjection: headingProjection,
		ChunkRecipeHash: chunk.Recipe2().Hash(), DocumentRecipeHash: embedding.DocumentRecipe1().Hash(), QueryRecipeHash: embedding.QueryRecipe1().Hash(), LexicalRecipeHash: lexical.Recipe1().Hash(), RetrievalPolicyHash: policy.Hash(), NormalizerVersion: normalizer.Version, LabelNormalizer: "corpus-labels/1", NumberNormalizationVersion: retrieval.NumberNormalizationVersion, StatusCodesSHA256: fmt.Sprintf("%x", sha256.Sum256(status)), ValidityRulesVersion: validity, CalibrationPolicy: "provisional-old-product/balanced/1", LegacyCasesSHA256: s.cfg.Suite.Hashes.Legacy, DevelopmentCasesSHA256: s.cfg.Suite.Hashes.Development, PostgreSQLMajor: s.cfg.Versions.PostgreSQLMajor, PGVectorVersion: s.cfg.Versions.PGVector, LtreeVersion: s.cfg.Versions.Ltree, PgDumpVersion: s.cfg.Versions.PgDump, PgRestoreVersion: s.cfg.Versions.PgRestore}
	if len(s.cfg.Suite.Development) > 0 {
		r.CalibrationPolicy = "old-product+development/balanced/1"
	}
	if schemaVersion == 8 {
		if snapshot.ClassificationSetSHA256 != "" {
			return withGapRecipe(r.hashVersion("corpus/7"), snapshot)
		}
		return withGapRecipe(r.hashVersion("corpus/6"), snapshot)
	}
	if snapshot.ClassificationSetSHA256 != "" {
		return withGapRecipe(r.hashVersion("corpus/9"), snapshot)
	}
	return withGapRecipe(r.hash(), snapshot)
}
