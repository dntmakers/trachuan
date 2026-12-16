package build

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type bindingOptions struct {
	buildRecipeHash   string
	recipe            *retrieval.Recipe
	recipe2           bool
	legacySchema      bool
	missingProjection bool
	schemaOverride    int
	invalidKnowledge  bool
	durations         map[string]int64
	taxonomy          *TaxonomyStats
	badRecipeField    string
	nullChunk         bool
}

func bindingArtifact(t *testing.T, binding *string, oldRecipe bool, options ...bindingOptions) (artifact.Store, artifact.Result, stage.Run, Config, string) {
	opts := bindingOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	t.Helper()
	cfg := Config{Suite: evaluation.Suite{Hashes: evaluation.FixtureHashes{IdentityMap: "map", Development: "current-fixture"}}}
	lock := &stage.LockedPredecessor{ReportSHA256: "none", Release: "none", IdentitySHA256: "none"}
	run := stage.Run{Country: "vn", Rel: "20990101", Snapshot: stage.Snapshot{SourceListHash: "sources", SourceList: []byte(`{"country":"vn","status_codes":{}}`), WorkerVersion: "worker", LockedPredecessor: lock}}
	inv := Inventory{Country: "vn", SourceListHash: "sources"}
	input := New(cfg).frozenInputHash(run, inv, correctionInput{})
	recipe := New(cfg).Recipe(run.Snapshot)
	if opts.legacySchema {
		run.Snapshot.LockedPredecessor = nil
		input = historicalInputHash(run, inv, cfg)
		recipe = New(cfg).recipeForSchema(run.Snapshot, retrieval.Recipe3(), 8)
	}
	if opts.recipe2 {
		recipe = New(cfg).recipeForRetrieval(run.Snapshot, retrieval.Recipe2())
	}
	if opts.buildRecipeHash != "" {
		recipe = opts.buildRecipeHash
	}
	rowRecipe := recipe
	if oldRecipe {
		rowRecipe = strings.Repeat("b", 64)
	}
	dump := []byte("synthetic dump")
	calibration := []byte(`{"threshold":0}`)
	record := map[string]any{
		"heading_exclusions_sha256": hashBytes([]byte("[]")), "heading_scan_sha256": hashBytes([]byte("{}")), "taxonomy": TaxonomyStats{}, "version": 1, "country": run.Country, "rel": run.Rel, "database_name": "corpus_vn_20990101", "schema_version": corpusdb.SchemaVersion,
		"predecessor_release": lock.Release, "predecessor_identity_sha256": lock.IdentitySHA256,
		"build_input_hash": input, "build_recipe_hash": rowRecipe, "source_manifest_hash": inv.SourceManifestHash(), "identity_inventory_hash": inv.IdentityHash(), "identity_map_sha256": "map",
		"worker_version": "worker", "built_at": time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
		"durations_ms": map[string]int64{"total": 1},
		"dump":         map[string]any{"sha256": hashBytes(dump), "bytes": len(dump), "format": "custom"},
	}
	if opts.schemaOverride != 0 {
		record["schema_version"] = opts.schemaOverride
	}
	if opts.legacySchema {
		record["schema_version"] = 8
		delete(record, "predecessor_release")
		delete(record, "predecessor_identity_sha256")
	} else if !opts.missingProjection {
		header := releasechanges.Header{Version: releasechanges.Version, Country: run.Country, Release: run.Rel, Baseline: true}
		h, hashErr := releasechanges.NewHasher(header)
		if hashErr != nil {
			t.Fatal(hashErr)
		}
		record["changes_projection"] = ProjectionDigest{Version: releasechanges.Version, SHA256: h.Sum()}
		record["changes_counts"] = h.Counts()
	}
	doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	record["dense_recipe"] = retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()}
	record["lexical_recipe"] = lexical.Recipe1()
	record["chunk_recipe"] = json.RawMessage(`{"version":2}`)
	if opts.nullChunk {
		record["chunk_recipe"] = json.RawMessage(`null`)
	}
	if opts.badRecipeField != "" {
		record[opts.badRecipeField] = json.RawMessage(`{"large":` + strings.Repeat("9", 401) + `}`)
	}
	policy := retrieval.Recipe4()
	if opts.legacySchema {
		policy = retrieval.Recipe3()
	}
	if opts.recipe2 {
		policy = retrieval.Recipe2()
	}
	if opts.recipe != nil {
		policy = *opts.recipe
	}
	threshold := 0.0
	policy.Abstention.Threshold = &threshold
	policy.Abstention.CalibrationSHA256 = hashBytes(calibration)
	record["retrieval_recipe"] = policy
	if opts.durations != nil {
		record["durations_ms"] = opts.durations
	}
	if binding != nil {
		record["development_cases_sha256"] = *binding
	}
	if opts.taxonomy != nil {
		record["taxonomy"] = *opts.taxonomy
		record["taxonomy_version"] = "fixture-version"
	}
	files := map[string]any{"heading-exclusions.json": json.RawMessage(`[]`), "heading-scan.json": json.RawMessage(`{}`), "build.json": record, "inputs.json": inv, "calibration.json": json.RawMessage(calibration), "validity-review.json": json.RawMessage(`{"version":1,"entries":[]}`)}
	artifacts := artifact.Store{Root: t.TempDir()}
	art, err := artifacts.Publish(context.Background(), "build", input, rowRecipe, func(dir string) error {
		for name, value := range files {
			data, err := json.Marshal(value)
			if err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				return err
			}
		}
		if opts.invalidKnowledge {
			if writeErr := os.WriteFile(filepath.Join(dir, "knowledge.yaml"), []byte("invalid"), 0600); writeErr != nil {
				return writeErr
			}
			if writeErr := os.WriteFile(filepath.Join(dir, "knowledge-report.json"), []byte("[]"), 0600); writeErr != nil {
				return writeErr
			}
		}
		return os.WriteFile(filepath.Join(dir, "corpus.dump"), dump, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return artifacts, art, run, cfg, rowRecipe
}

func historicalInputHash(run stage.Run, inv Inventory, cfg Config) string {
	base := stage.RecipeHash("build-input", "2", run.Country, run.Rel, inv.SourceManifestHash(), "8", cfg.Suite.Hashes.IdentityMap)
	return withHeadingExclusions(withDevelopmentHash(base, cfg.Suite.Hashes.Development), hashBytes([]byte("[]")))
}

func TestVerifyBuildArtifact_PreservesVerifiedCalibration(t *testing.T) {
	binding := "current-fixture"
	store, art, run, cfg, _ := bindingArtifact(t, &binding, false)
	record, _, err := verifyBuildArtifact(store, art, run, cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.Abs(art.Path), "calibration.json")
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(`{"threshold":0.50000000000000001}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := string(record.CalibrationJSON()); got != `{"threshold":0}` {
		t.Fatalf("verified calibration changed: %s", got)
	}
}

func TestVerifiedBuildBindsRunSnapshot(t *testing.T) {
	run := stage.Run{ID: 1, Country: "vn", Rel: "20990101", Generation: 2}
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	verified := VerifiedBuild{valid: true, runHash: sha256.Sum256(raw)}
	if !verified.ValidFor(run) {
		t.Fatal("verified run rejected")
	}
	run.Generation++
	if verified.ValidFor(run) || (VerifiedBuild{}).ValidFor(run) {
		t.Fatal("accepted different or unverified run")
	}
	run.Generation--
	run.Snapshot.WorkerVersion = "changed"
	if verified.ValidFor(run) {
		t.Fatal("accepted changed snapshot")
	}
}

func TestVerifyBuildArtifact_RejectsUnknownSchemaBeforeKnowledge(t *testing.T) {
	binding := "current-fixture"
	artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false, bindingOptions{schemaOverride: 12, invalidKnowledge: true})
	_, _, err := verifyBuildArtifact(artifacts, art, run, cfg)
	if err == nil || !strings.Contains(err.Error(), "unsupported law schema") {
		t.Fatalf("expected unsupported schema, got %v", err)
	}
}

func TestVerifyBuildArtifact_Schema9WithKnowledge(t *testing.T) {
	const input = "e7f5f903994b0b047e2dc5f7ec00dcf282e8a0be9e4a8f12fcf8ee1a8931359d"
	const recipe = "6cbccde49cfa2db17700202e8058a7c82c81c5b9676c7dba01d37d3479413849"
	cfg := Config{Suite: evaluation.Suite{Hashes: evaluation.FixtureHashes{IdentityMap: "map", Development: "current-fixture"}}}
	run := stage.Run{Country: "vn", Rel: "20990101", Snapshot: stage.Snapshot{SourceListHash: "sources", SourceList: []byte(`{"country":"vn","status_codes":{}}`), WorkerVersion: "worker", LockedPredecessor: &stage.LockedPredecessor{ReportSHA256: "none", Release: "none", IdentitySHA256: "none"}}}
	artifacts := artifact.Store{Root: t.TempDir()}
	art, err := artifacts.Publish(context.Background(), "build", input, recipe, func(dir string) error {
		entries, readErr := os.ReadDir("testdata/schema9-knowledge")
		if readErr != nil {
			return readErr
		}
		for _, entry := range entries {
			data, fileErr := os.ReadFile(filepath.Join("testdata/schema9-knowledge", entry.Name()))
			if fileErr != nil {
				return fileErr
			}
			if entry.Name() == "build.json" {
				var fields map[string]any
				if fileErr = json.Unmarshal(data, &fields); fileErr != nil {
					return fileErr
				}
				doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
				fields["dense_recipe"] = retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()}
				fields["lexical_recipe"] = lexical.Recipe1()
				fields["chunk_recipe"] = map[string]any{"version": 2}
				if data, fileErr = json.Marshal(fields); fileErr != nil {
					return fileErr
				}
			}
			if fileErr = os.WriteFile(filepath.Join(dir, entry.Name()), data, 0600); fileErr != nil {
				return fileErr
			}
		}
		return os.WriteFile(filepath.Join(dir, "corpus.dump"), []byte("synthetic dump"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	record, _, err := verifyBuildArtifact(artifacts, art, run, cfg)
	if err != nil || record.SchemaVersion != 9 || record.BuildInputHash != input || record.BuildRecipeHash != recipe {
		t.Fatalf("record=%+v err=%v", record, err)
	}
}

func TestVerifyBuildArtifact_LegacySchema8(t *testing.T) {
	binding := "current-fixture"
	artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false, bindingOptions{legacySchema: true})
	record, _, err := verifyBuildArtifact(artifacts, art, run, cfg)
	if err != nil || record.SchemaVersion != 8 {
		t.Fatalf("schema=%d error=%v", record.SchemaVersion, err)
	}
}

func TestVerifyBuildArtifact_RejectsMissingProjection(t *testing.T) {
	binding := "current-fixture"
	artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false, bindingOptions{missingProjection: true})
	if _, _, err := verifyBuildArtifact(artifacts, art, run, cfg); err == nil || !strings.Contains(err.Error(), "projection") {
		t.Fatalf("error = %v", err)
	}
}

func TestVerifyBuildArtifact_RejectsMissingPredecessorLock(t *testing.T) {
	binding := "current-fixture"
	artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false)
	run.Snapshot.LockedPredecessor = nil
	if _, _, err := verifyBuildArtifact(artifacts, art, run, cfg); err == nil || !strings.Contains(err.Error(), "predecessor") {
		t.Fatalf("error = %v", err)
	}
}

func TestVerifyBuildArtifact_RejectsPredecessorMismatch(t *testing.T) {
	binding := "current-fixture"
	artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false)
	run.Snapshot.LockedPredecessor.Release = "another"
	if _, _, err := verifyBuildArtifact(artifacts, art, run, cfg); err == nil || !strings.Contains(err.Error(), "predecessor") {
		t.Fatalf("error = %v", err)
	}
}

func TestVerifyBuildArtifact_Durations(t *testing.T) {
	for _, tc := range []struct {
		name      string
		durations map[string]int64
		valid     bool
	}{
		{"legacy", map[string]int64{"total": 1}, true},
		{"phases and future key", map[string]int64{"total": 5, "plan": 1, "prepare": 1, "load": 1, "load_documents": 1, "load_chunks": 0, "load_lexical": 0, "load_relations": 0, "load_validity": 0, "indexes": 0, "analyze": 0, "calibrate": 0, "metrics": 0, "dump": 0, "dump_hash": 0, "load_taxonomy": 0}, true},
		{"negative", map[string]int64{"total": 1, "future": -1}, false},
		{"missing total", map[string]int64{"plan": 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binding := "current-fixture"
			artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false, bindingOptions{durations: tc.durations})
			_, _, err := verifyBuildArtifact(artifacts, art, run, cfg)
			if (err == nil) != tc.valid {
				t.Fatalf("verification error = %v, valid = %v", err, tc.valid)
			}
		})
	}
}

func TestVerifyBuildArtifact_DevelopmentBinding(t *testing.T) {
	for _, tc := range []struct {
		name, binding string
		missing       bool
		want          string
	}{
		{name: "predates binding", missing: true, want: "build predates development fixture binding and must be rebuilt"},
		{name: "different binding", binding: "different-fixture", want: "build artifact identity mismatch"},
		{name: "current binding", binding: "current-fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var binding *string
			if !tc.missing {
				binding = &tc.binding
			}
			artifacts, art, run, cfg, _ := bindingArtifact(t, binding, tc.missing)
			_, dump, err := verifyBuildArtifact(artifacts, art, run, cfg)
			if tc.want != "" {
				if err == nil || err.Error() != tc.want {
					t.Fatalf("error = %v, want %q", err, tc.want)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(dump)
				if err != nil || string(data) != "synthetic dump" {
					t.Fatalf("verified dump: %v", err)
				}
			}
		})
	}
}

func TestVerifyForRun_AcceptsNullChunkAsAbsent(t *testing.T) {
	binding := "current-fixture"
	artifacts, art, run, cfg, rowRecipe := bindingArtifact(t, &binding, false, bindingOptions{nullChunk: true})
	raw, err := json.Marshal(map[string]any{"items": []any{map[string]any{"stage": "build", "item_key": "vn/20990101", "state": "done", "path": art.Path, "input_hash": art.InputHash, "recipe_hash": rowRecipe, "artifact_sha256": art.SHA256}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyForRun(context.Background(), cfg, inventoryQueryStub{raw: raw}, artifacts, run); err != nil {
		t.Fatalf("refused absent chunk recipe: %v", err)
	}
}

func TestVerifyForRun_RejectsInadmissibleBuildRecipes(t *testing.T) {
	for _, field := range []string{"dense_recipe", "lexical_recipe", "chunk_recipe"} {
		t.Run(field, func(t *testing.T) {
			binding := "current-fixture"
			artifacts, art, run, cfg, rowRecipe := bindingArtifact(t, &binding, false, bindingOptions{badRecipeField: field})
			raw, err := json.Marshal(map[string]any{"items": []any{map[string]any{"stage": "build", "item_key": "vn/20990101", "state": "done", "path": art.Path, "input_hash": art.InputHash, "recipe_hash": rowRecipe, "artifact_sha256": art.SHA256}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = VerifyForRun(context.Background(), cfg, inventoryQueryStub{raw: raw}, artifacts, run); err == nil {
				t.Fatal("accepted inadmissible " + field)
			}
		})
	}
}

func TestVerifyForRun_DevelopmentBinding(t *testing.T) {
	for _, tc := range []struct {
		name, binding string
		missing       bool
		rowMismatch   bool
		want          string
	}{
		{name: "predates binding", missing: true, want: "build predates development fixture binding and must be rebuilt"},
		{name: "different binding", binding: "different-fixture", want: "build artifact identity mismatch"},
		{name: "current binding", binding: "current-fixture"},
		{name: "committed row recipe mismatch", binding: "current-fixture", rowMismatch: true, want: "invalid committed build artifact"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var binding *string
			if !tc.missing {
				binding = &tc.binding
			}
			artifacts, art, run, cfg, rowRecipe := bindingArtifact(t, binding, tc.missing)
			if tc.rowMismatch {
				rowRecipe = strings.Repeat("c", 64)
			}
			raw, err := json.Marshal(map[string]any{"items": []any{map[string]any{"stage": "build", "item_key": "vn/20990101", "state": "done", "path": art.Path, "input_hash": art.InputHash, "recipe_hash": rowRecipe, "artifact_sha256": art.SHA256}}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := VerifyForRun(context.Background(), cfg, inventoryQueryStub{raw: raw}, artifacts, run)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %v, want %q", err, tc.want)
				}
			} else if err != nil || got.Path != art.Path {
				t.Fatalf("committed artifact = %+v, error = %v", got, err)
			}
		})
	}
}

func TestVerifyBuildArtifact_PopulatedTaxonomy(t *testing.T) {
	binding := "current-fixture"
	stats := TaxonomyStats{Nodes: 5, Served: 3, Seeds: 1, Overrides: 1, Excluded: 1, MissingArticles: 1, MissingOverrideTargets: 1}
	artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false, bindingOptions{taxonomy: &stats})
	record, _, err := verifyBuildArtifact(artifacts, art, run, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if record.Taxonomy == nil || *record.Taxonomy != stats || record.TaxonomyVersion != "fixture-version" {
		t.Fatalf("taxonomy=%+v version=%q", record.Taxonomy, record.TaxonomyVersion)
	}
}

func TestVerifyForRun_Recipe2ArtifactAndCommittedHash(t *testing.T) {
	binding := "current-fixture"
	artifacts, art, run, cfg, recipe := bindingArtifact(t, &binding, false, bindingOptions{recipe2: true})
	for _, mismatch := range []bool{false, true} {
		row := recipe
		if mismatch {
			row = New(cfg).Recipe(run.Snapshot)
		}
		raw, err := json.Marshal(map[string]any{"items": []any{map[string]any{"stage": "build", "item_key": "vn/20990101", "state": "done", "path": art.Path, "input_hash": art.InputHash, "recipe_hash": row, "artifact_sha256": art.SHA256}}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = VerifyForRun(context.Background(), cfg, inventoryQueryStub{raw: raw}, artifacts, run)
		if (err != nil) != mismatch {
			t.Fatalf("mismatch %t error %v", mismatch, err)
		}
	}
}
