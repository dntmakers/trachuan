package build

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/exactjson"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var errInvalidDatabase = errors.New("invalid corpus database")

func incompleteDatabase(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, errInvalidDatabase) || errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "42P01")
}

func validateDatabase(ctx context.Context, cfg Config, name string, record BuildRecord) error {
	c, err := pgx.ParseConfig(cfg.BuilderURL)
	if err != nil {
		return fmt.Errorf("parse builder configuration: %w", err)
	}
	c.Database = name
	db, err := pgx.ConnectConfig(ctx, c)
	if err != nil {
		return fmt.Errorf("connect corpus database: %w", err)
	}
	defer func() { _ = db.Close(context.Background()) }()
	var matches bool
	matches, err = matchReleaseRecord(ctx, db, record, true)
	if err != nil {
		return fmt.Errorf("read corpus release: %w", err)
	}
	if !matches {
		return fmt.Errorf("release mismatch: %w", errInvalidDatabase)
	}
	for _, table := range []string{"document", "document_summary", "source_file", "provision", "provision_validity", "chunk", "lexical_df", "relation", "coverage_gap", "taxonomy_node", "taxonomy_assignment", "release_change_set", "release_change", "release"} {
		if record.SchemaVersion < 9 && (table == "release_change_set" || table == "release_change") {
			continue
		}
		expected, ok := record.Counts[table]
		if !ok {
			return fmt.Errorf("missing corpus count for %s: %w", table, errInvalidDatabase)
		}
		var actual int64
		if err = db.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&actual); err != nil {
			return fmt.Errorf("count corpus table %s: %w", table, err)
		}
		if actual != expected {
			return fmt.Errorf("corpus count mismatch for %s: %w", table, errInvalidDatabase)
		}
	}
	if record.SchemaVersion >= 9 {
		projection, readErr := corpusdb.ReadReleaseChanges(ctx, db, corpusdb.ReleaseChangeLimits(), nil)
		if readErr != nil {
			return projectionReadError(readErr)
		}
		run := stage.Run{Country: record.Country, Rel: record.Rel, Snapshot: stage.Snapshot{LockedPredecessor: &stage.LockedPredecessor{Release: record.PredecessorRelease, IdentitySHA256: record.PredecessorIdentitySHA256}}}
		header, headerErr := ProjectionHeader(run)
		if headerErr != nil {
			return fmt.Errorf("projection header: %w", headerErr)
		}
		if compareErr := CompareProjection(record, header, projection); compareErr != nil {
			return fmt.Errorf("%w: %w", errInvalidDatabase, compareErr)
		}
	}
	if err = db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM provision p JOIN document d ON d.id=p.document_id WHERE (p.locator IS NULL) <> (d.text_source='source_tree'))`).Scan(&matches); err != nil {
		return fmt.Errorf("validate provision locators: %w", err)
	}
	if !matches {
		return fmt.Errorf("invalid provision locator: %w", errInvalidDatabase)
	}
	if err = db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM document d LEFT JOIN document_summary s ON s.document_key=d.key WHERE (s.document_key IS NULL AND NOT `+summaryOmissionSQL+`) OR (s.document_key IS NOT NULL AND (s.class<>d.class OR (s.status_class,s.status_basis,s.is_current,s.validity_conflict,s.eff_from,s.eff_to) IS DISTINCT FROM (d.status_class,d.status_basis,d.is_current,d.validity_conflict,d.eff_from,d.eff_to))))`).Scan(&matches); err != nil {
		return fmt.Errorf("validate summary status inputs: %w", err)
	}
	if !matches {
		return fmt.Errorf("summary document mismatch: %w", errInvalidDatabase)
	}
	if err = validateTaxonomy(ctx, db, record); err != nil {
		return err
	}
	return nil
}

func validateLocked(ctx context.Context, admin *pgx.Conn, cfg Config, name string, record BuildRecord) error {
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := watchLock(work, admin, cancel, nil)
	err := validateDatabase(work, cfg, name, record)
	watchErr := stop()
	if watchErr != nil {
		return watchErr
	}
	if pingErr := admin.Ping(ctx); pingErr != nil {
		return fmt.Errorf("build lock lost: %w", pingErr)
	}
	return err
}

func matchReleaseRecord(ctx context.Context, db detectorDatabaseQueryer, record BuildRecord, initialEvaluation bool) (bool, error) {
	const query = `SELECT country=$1 AND rel=$2 AND schema_version=$3 AND taxonomy_version=$4 AND lexical_stats=$5::jsonb AND source_manifest_hash=$6 AND build_input_hash=$7 AND build_recipe_hash=$8 AND built_at=$9 AND (NOT $10::boolean OR evaluation_summary=$11::jsonb), dense_recipe::text, chunk_recipe::text, lexical_recipe::text, retrieval_recipe::text FROM release WHERE singleton`
	var matches bool
	var dense, chunk, lexical, retrieval []byte
	err := db.QueryRow(ctx, query, record.Country, record.Rel, record.SchemaVersion, record.TaxonomyVersion,
		record.LexicalStats, record.SourceManifestHash, record.BuildInputHash, record.BuildRecipeHash,
		record.BuiltAt, initialEvaluation, initialEvaluationSummary()).Scan(&matches, &dense, &chunk, &lexical, &retrieval)
	if err != nil || !matches {
		return false, err
	}
	return exactjson.EqualJSON(dense, record.DenseRecipe) && exactjson.EqualJSON(chunk, record.ChunkRecipe) &&
		exactjson.EqualJSON(lexical, record.LexicalRecipe) && exactjson.EqualJSON(retrieval, record.RetrievalRecipe), nil
}
