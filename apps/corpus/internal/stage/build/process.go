package build

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/builderurl"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/temporal"
)

func (s *Stage) Process(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (output stage.Output, resultErr error) {
	started := time.Now()
	timings := phases{}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Minute)
	defer cancel()
	if run.Snapshot.LockedPredecessor == nil {
		return stage.Output{}, fmt.Errorf("build has no locked predecessor")
	}
	if s.cfg.Now == nil {
		return stage.Output{}, fmt.Errorf("missing build clock")
	}
	inputKnowledge, err := s.cfg.Knowledge.forMode(run.Country, run.Snapshot.GapPolicy != nil)
	if err != nil {
		return stage.Output{}, err
	}
	classification, err := readBuildClassification(ctx, env.Artifacts, run, s.cfg.Taxonomy.version)
	if err != nil {
		return stage.Output{}, err
	}
	adminCfg, err := builderurl.ConnConfig(s.cfg.BuilderURL)
	if err != nil {
		return stage.Output{}, fmt.Errorf("parse builder connection: %w", err)
	}
	adminCfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, adminCfg)
	if err != nil {
		return stage.Output{}, fmt.Errorf("connect builder: %w", err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	if err = lock(ctx, admin, run.Country, run.Rel); err != nil {
		return stage.Output{}, err
	}
	defer func() { _ = unlock(context.Background(), admin, run.Country, run.Rel) }()
	if err = checkGeneration(ctx, env, run); err != nil {
		return stage.Output{}, err
	}
	entries, correction, err := s.cfg.Corrections.pinned()
	if err != nil {
		return stage.Output{}, temporal.NewNonRetryableApplicationError("inventory_changed", "inventory_changed", err)
	}
	exclusions, exclusionsHash, err := s.cfg.HeadingExclusions.pinned()
	if err != nil {
		return stage.Output{}, temporal.NewNonRetryableApplicationError("inventory_changed", "inventory_changed", err)
	}
	phaseStart := time.Now()
	planned, verified, err := s.plan(ctx, env, run)
	if err != nil {
		return stage.Output{}, err
	}
	if len(planned) != 1 || planned[0].Key != item.Key || planned[0].InputHash != item.InputHash {
		return stage.Output{}, temporal.NewNonRetryableApplicationError("inventory_changed", "inventory_changed", nil)
	}
	inv, err := LoadInventory(ctx, store.New(env.DB), run, "embed")
	if err != nil {
		return stage.Output{}, err
	}
	identityInventoryHash := inv.IdentityHash()
	if s.frozenInputHash(run, inv, correction) != item.InputHash {
		return stage.Output{}, temporal.NewNonRetryableApplicationError("inventory_changed", "inventory_changed", nil)
	}
	timings.observe("plan", phaseStart)
	recipeHash := s.Recipe(run.Snapshot)
	if len(item.InputHash) != 64 || len(recipeHash) != 64 {
		return stage.Output{}, fmt.Errorf("invalid build hashes")
	}
	name := "corpus_tmp_" + run.Country + "_" + item.InputHash[:24]
	marker, err := encodeOwnershipMarker(ownershipMarker{RunKey: run.Country + "/" + run.Rel, InputHash: item.InputHash, RecipeHash: recipeHash, Instance: "built"})
	if err != nil {
		return stage.Output{}, err
	}
	phaseStart = time.Now()
	if err = s.cfg.checkDisks(env.Artifacts.Root, s.cfg.beforeBytes()); err != nil {
		return stage.Output{}, err
	}
	if err = recreateTemporary(ctx, admin, s.cfg, name, marker); err != nil {
		return stage.Output{}, err
	}
	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()
	stopWatch := watchLock(workCtx, admin, cancelWork, func() error { return s.cfg.checkDisks(env.Artifacts.Root, s.cfg.duringBytes()) })
	defer func() { resultErr = watchError(resultErr, stopWatch()) }()
	ctx = workCtx
	dbCfg, err := builderurl.PoolConfig(s.cfg.BuilderURL)
	if err != nil {
		return stage.Output{}, fmt.Errorf("parse corpus connection: %w", err)
	}
	dbCfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, dbCfg)
	if err != nil {
		return stage.Output{}, fmt.Errorf("open corpus pool: %w", err)
	}
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return stage.Output{}, fmt.Errorf("acquire corpus connection: %w", err)
	}
	defer conn.Release()
	actualVersions, err := inspectVersions(ctx, s.cfg, conn.Conn())
	if err != nil {
		return stage.Output{}, err
	}
	if actualVersions != s.cfg.Versions {
		return stage.Output{}, fmt.Errorf("build runtime versions changed")
	}
	if err = corpusdb.ApplyTables(ctx, conn.Conn(), 1024); err != nil {
		return stage.Output{}, err
	}
	timings.observe("prepare", phaseStart)
	codes, err := source.Parse(run.Snapshot.SourceList)
	if err != nil {
		return stage.Output{}, fmt.Errorf("parse sources: %w", err)
	}
	if err = s.cfg.Taxonomy.pinned(); err != nil {
		return stage.Output{}, temporal.NewNonRetryableApplicationError("inventory_changed", "inventory_changed", err)
	}
	if err = s.cfg.HeadingExclusions.unchanged(exclusionsHash); err != nil {
		return stage.Output{}, temporal.NewNonRetryableApplicationError("inventory_changed", "inventory_changed", err)
	}
	phaseStart = time.Now()
	counts, err := Load(ctx, conn.Conn(), inv, env.Artifacts, Recipes{Dense: embedding.DocumentRecipe1(), Lexical: lexical.Recipe1()}, codes.StatusCodes, entries, run.Rel[:4]+"-"+run.Rel[4:6]+"-"+run.Rel[6:8], LoadOptions{HeadingExclusions: exclusions, Pins: codes.VBPL.Pinned, CentralIssuers: codes.CentralIssuers, Taxonomy: s.cfg.Taxonomy, classification: classification, Knowledge: inputKnowledge, ObserveKnowledge: run.Snapshot.GapPolicy != nil, Durations: timings, verified: verified})
	if err != nil {
		return stage.Output{}, err
	}
	timings.observe("load", phaseStart)
	slog.Info("taxonomy stats", "stats", counts.Taxonomy)
	if _, err = conn.Exec(ctx, `SET maintenance_work_mem = '2GB'; SET max_parallel_maintenance_workers = 4`); err != nil {
		return stage.Output{}, fmt.Errorf("set index limits: %w", err)
	}
	phaseStart = time.Now()
	if err = corpusdb.ApplyIndexes(ctx, conn.Conn()); err != nil {
		return stage.Output{}, err
	}
	timings.observe("indexes", phaseStart)
	phaseStart = time.Now()
	if _, err = conn.Exec(ctx, `ANALYZE`); err != nil {
		return stage.Output{}, fmt.Errorf("analyze corpus: %w", err)
	}
	timings.observe("analyze", phaseStart)
	chunkJSON, _ := json.Marshal(chunk.Recipe2())
	doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	release := retrieval.Release{Country: run.Country, Rel: run.Rel, SchemaVersion: corpusdb.SchemaVersion, TaxonomyVersion: s.cfg.Taxonomy.version, DenseRecipe: retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()}, ChunkRecipe: chunkJSON, LexicalRecipe: lexical.Recipe1(), RetrievalRecipe: retrieval.Recipe4(), LexicalStats: counts.LexicalStats, SourceManifestHash: inv.SourceManifestHash(), BuildInputHash: item.InputHash, BuildRecipeHash: recipeHash, EvaluationSummary: initialEvaluationSummary(), BuiltAt: s.cfg.Now().UTC().Truncate(time.Microsecond)}
	phaseStart = time.Now()
	cal, err := calibrate(ctx, s.cfg, pool, release)
	if err != nil {
		return stage.Output{}, err
	}
	timings.observe("calibrate", phaseStart)
	calJSON, err := json.Marshal(cal)
	if err != nil {
		return stage.Output{}, fmt.Errorf("encode calibration: %w", err)
	}
	release.RetrievalRecipe.Abstention.Threshold = &cal.Threshold
	release.RetrievalRecipe.Abstention.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(calJSON))
	if err = insertRelease(ctx, conn.Conn(), release); err != nil {
		return stage.Output{}, err
	}
	projection, err := writeChangesProjection(ctx, conn.Conn(), env, run, inv, identityInventoryHash)
	if err != nil {
		return stage.Output{}, err
	}
	phaseStart = time.Now()
	tableCounts, relationBytes, indexBytes, err := databaseMetrics(ctx, conn.Conn(), counts)
	if err != nil {
		return stage.Output{}, err
	}
	timings.observe("metrics", phaseStart)
	addValidityCounts(tableCounts, counts.validity.counts)
	for reason, count := range exclusionCounts(inv) {
		tableCounts[reason] = count
	}
	if err = checkGeneration(ctx, env, run); err != nil {
		return stage.Output{}, err
	}
	if err = s.cfg.Taxonomy.pinned(); err != nil {
		return stage.Output{}, temporal.NewNonRetryableApplicationError("inventory_changed", "inventory_changed", err)
	}
	final, err := DatabaseName(run.Country, run.Rel)
	if err != nil {
		return stage.Output{}, err
	}
	scan, err := HeadingScan(ctx, conn.Conn(), run.Country, run.Rel, exclusions)
	if err != nil {
		return stage.Output{}, err
	}
	art, err := env.Artifacts.Publish(ctx, "build", item.InputHash, recipeHash, func(dir string) error {
		dumpPath := filepath.Join(dir, "corpus.dump")
		phaseStart = time.Now()
		if dumpErr := pgDump(ctx, s.cfg, name, dumpPath); dumpErr != nil {
			return dumpErr
		}
		timings.observe("dump", phaseStart)
		phaseStart = time.Now()
		dumpFile, openErr := os.Open(dumpPath)
		if openErr != nil {
			return fmt.Errorf("open dump: %w", openErr)
		}
		hasher := sha256.New()
		size, copyErr := io.Copy(hasher, dumpFile)
		closeErr := dumpFile.Close()
		if copyErr != nil {
			return fmt.Errorf("hash dump: %w", copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close dump: %w", closeErr)
		}
		timings.observe("dump_hash", phaseStart)
		timings["total"] = time.Since(started).Milliseconds()
		record := map[string]any{"version": 1, "country": run.Country, "rel": run.Rel, "database_name": final, "schema_version": corpusdb.SchemaVersion, "build_input_hash": item.InputHash, "build_recipe_hash": recipeHash, "source_manifest_hash": inv.SourceManifestHash(), "identity_inventory_hash": identityInventoryHash, "identity_map_sha256": s.cfg.Suite.Hashes.IdentityMap, "development_cases_sha256": s.cfg.Suite.Hashes.Development, "dense_recipe": release.DenseRecipe, "chunk_recipe": release.ChunkRecipe, "lexical_recipe": release.LexicalRecipe, "retrieval_recipe": release.RetrievalRecipe, "lexical_stats": release.LexicalStats, "taxonomy_version": release.TaxonomyVersion, "taxonomy": counts.Taxonomy, "counts": tableCounts, "postgres_version": s.cfg.Versions.PostgreSQLMajor, "pgvector_version": s.cfg.Versions.PGVector, "ltree_version": s.cfg.Versions.Ltree, "pg_dump_version": s.cfg.Versions.PgDump, "worker_version": run.Snapshot.WorkerVersion, "durations_ms": timings, "relation_bytes": relationBytes, "index_bytes": indexBytes, "dump": map[string]any{"sha256": fmt.Sprintf("%x", hasher.Sum(nil)), "bytes": size, "format": "custom"}, "built_at": release.BuiltAt}
		record["changes_projection"] = ProjectionDigest{Version: projection.Header.Version, SHA256: projection.Digest}
		record["changes_counts"] = projection.Counts
		record["predecessor_release"] = run.Snapshot.LockedPredecessor.Release
		record["predecessor_identity_sha256"] = run.Snapshot.LockedPredecessor.IdentitySHA256
		if classification != nil {
			record["classification_set_sha256"] = run.Snapshot.ClassificationSetSHA256
			record["classification_policy_sha256"] = classification.PolicyHash
		}
		record["summary"] = counts.Summary
		if inv.Version == 2 || correction.nonempty {
			record["corrections_sha256"] = correction.hash
		}
		scanHash, e := WriteHeadingScan(dir, scan)
		if e != nil {
			return e
		}
		recordHeadingEvidence(record, scanHash, exclusionsHash)
		exclusionsJSON, e := json.Marshal(exclusions)
		if e != nil {
			return fmt.Errorf("encode heading exclusions: %w", e)
		}
		if e = os.WriteFile(filepath.Join(dir, "heading-exclusions.json"), exclusionsJSON, 0600); e != nil {
			return fmt.Errorf("write heading exclusions: %w", e)
		}
		if inv.Version == 2 || len(inv.Provenance.DetailTimes) > 0 {
			provenanceBytes, provenanceErr := json.Marshal(inv.Provenance)
			if provenanceErr != nil {
				return fmt.Errorf("encode provenance: %w", provenanceErr)
			}
			if e = os.WriteFile(filepath.Join(dir, "provenance.json"), provenanceBytes, 0600); e != nil {
				return fmt.Errorf("write provenance: %w", e)
			}
			record["provenance_sha256"] = hashBytes(provenanceBytes)
		}
		var knowledgeReportHash string
		if run.Snapshot.GapPolicy != nil {
			if !inputKnowledge.Empty() {
				data, reportErr := encodeKnowledgeReport(run.Country, run.Rel, inputKnowledge, counts.knowledge)
				if reportErr != nil {
					return reportErr
				}
				if e = os.WriteFile(filepath.Join(dir, knowledgeFileName), inputKnowledge.data, 0600); e != nil {
					return fmt.Errorf("write knowledge: %w", e)
				}
				if e = os.WriteFile(filepath.Join(dir, knowledgeReportName), data, 0600); e != nil {
					return fmt.Errorf("write knowledge report: %w", e)
				}
				knowledgeReportHash = hashBytes(data)
			}
			profile, profileErr := knowledgeProfile(run.Snapshot, inputKnowledge.hash, knowledgeReportHash)
			if profileErr != nil {
				return profileErr
			}
			record["gap_contract"] = profile
		} else if e = writeKnowledgeArtifact(dir, inputKnowledge, counts.knowledge); e != nil {
			return e
		}
		if e = writeReportsArtifact(dir, s.cfg.Reports); e != nil {
			return e
		}
		reviewJSON, e := encodeValidityReview(counts.validity.reviews, counts.validity.partialDocuments)
		if e != nil {
			return e
		}
		for _, f := range []struct {
			name  string
			value any
		}{{"inputs.json", inv}, {"build.json", record}, {"calibration.json", json.RawMessage(calJSON)}, {"validity-review.json", json.RawMessage(reviewJSON)}} {
			b, e := json.Marshal(f.value)
			if e != nil {
				return fmt.Errorf("encode %s: %w", f.name, e)
			}
			if e = os.WriteFile(filepath.Join(dir, f.name), b, 0600); e != nil {
				return fmt.Errorf("write %s: %w", f.name, e)
			}
		}
		if e := checkGeneration(ctx, env, run); e != nil {
			return e
		}
		if e := s.cfg.Taxonomy.pinned(); e != nil {
			return fmt.Errorf("verify taxonomy: %w", e)
		}
		if e := s.cfg.HeadingExclusions.unchanged(exclusionsHash); e != nil {
			return e
		}
		return ctx.Err()
	})
	if err != nil {
		return stage.Output{}, fmt.Errorf("publish build: %w", err)
	}
	if err = stopWatch(); err != nil {
		return stage.Output{}, err
	}
	if err = admin.Ping(ctx); err != nil {
		return stage.Output{}, fmt.Errorf("build lock lost: %w", err)
	}
	return stage.Output{Artifact: &art, State: "done"}, nil
}

func checkGeneration(ctx context.Context, env stage.Env, run stage.Run) error {
	generation, err := store.New(env.DB).GetRunGeneration(ctx, run.ID)
	if err != nil {
		return fmt.Errorf("read run generation: %w", err)
	}
	if int(generation) != run.Generation {
		return stage.ErrSuperseded
	}
	return nil
}

func insertRelease(ctx context.Context, conn *pgx.Conn, r retrieval.Release) error {
	_, err := conn.Exec(ctx, `INSERT INTO release(singleton,country,rel,schema_version,taxonomy_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,lexical_stats,source_manifest_hash,build_input_hash,build_recipe_hash,evaluation_summary,built_at) VALUES(true,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, r.Country, r.Rel, r.SchemaVersion, r.TaxonomyVersion, r.DenseRecipe, r.ChunkRecipe, r.LexicalRecipe, r.RetrievalRecipe, r.LexicalStats, r.SourceManifestHash, r.BuildInputHash, r.BuildRecipeHash, r.EvaluationSummary, r.BuiltAt)
	if err != nil {
		return fmt.Errorf("insert release: %w", err)
	}
	return nil
}

func (*Stage) Rows(context.Context, stage.Env, artifact.Result) (func(context.Context, pgx.Tx, int64) error, error) {
	return nil, nil
}

func (s *Stage) Resolve(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) (stage.Resolution, error) {
	if item.Key != run.Country+"/"+run.Rel || item.InputHash != art.InputHash {
		return stage.Resolution{}, fmt.Errorf("build item identity mismatch")
	}
	db, err := EnsureDatabase(ctx, s.cfg, env.Artifacts, art, run)
	if err != nil {
		return stage.Resolution{}, fmt.Errorf("resolve build database: %w", err)
	}
	gaps, err := buildGaps(ctx, s.cfg, db.Name)
	if err != nil {
		return stage.Resolution{}, err
	}
	return stage.Resolution{Gaps: gaps}, nil
}

func initialEvaluationSummary() json.RawMessage {
	return json.RawMessage(`{"status":"not_run","release_eligible":false}`)
}
