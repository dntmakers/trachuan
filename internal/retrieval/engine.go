package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context, db *pgxpool.Pool, embedder Embedder, options Options) (*Engine, error) {
	r, err := ReadRelease(ctx, db)
	if err != nil {
		if gone := databaseFailure("read release failed", err); errors.Is(gone, ErrReleaseGone) {
			return nil, gone
		}
		return nil, err
	}
	return openEngine(ctx, db, embedder, r, options, false)
}

func OpenDraft(ctx context.Context, db *pgxpool.Pool, embedder Embedder, release Release, options Options) (*Engine, error) {
	return openEngine(ctx, db, embedder, release, options, true)
}

func openEngine(ctx context.Context, db *pgxpool.Pool, embedder Embedder, r Release, options Options, draft bool) (*Engine, error) {
	if db == nil || embedder == nil || options.Now == nil || (options.Profile != "serving" && options.Profile != "evaluation") {
		return nil, errors.New("invalid engine dependencies")
	}
	recipe := r.RetrievalRecipe
	if draft {
		if recipe.Abstention.Threshold != nil || recipe.Abstention.CalibrationSHA256 != "" {
			return nil, errors.New("invalid draft calibration")
		}
	} else {
		if recipe.Abstention.Threshold == nil || math.IsNaN(*recipe.Abstention.Threshold) || math.IsInf(*recipe.Abstention.Threshold, 0) || !validHash(recipe.Abstention.CalibrationSHA256) {
			return nil, errors.New("invalid release calibration")
		}
	}
	s := r.LexicalStats
	if r.Country != "vn" || r.Rel == "" || !slices.Contains(corpusdb.SupportedSchemaVersions(), r.SchemaVersion) || !recipe.Supported() || r.LexicalRecipe != lexical.Recipe1() || !validObject(r.ChunkRecipe) || !validObject(r.EvaluationSummary) || !validHash(r.SourceManifestHash) || !validHash(r.BuildInputHash) || !validHash(r.BuildRecipeHash) || r.BuiltAt.IsZero() || s.Version != 1 || s.N < 0 || s.TotalTokens < 0 || s.AvgDL <= 0 || math.IsNaN(s.AvgDL) || math.IsInf(s.AvgDL, 0) || !validHash(s.VocabularySHA256) || !validHash(s.DFSHA256) || s.DistinctTerms < 0 || s.OccupiedDimensions < 0 || s.CollisionTerms != s.DistinctTerms-s.OccupiedDimensions {
		return nil, errors.New("invalid release metadata")
	}
	running, err := embedder.Recipe(ctx)
	if err != nil {
		return nil, fmt.Errorf("read embedder recipe failed: %w", err)
	}
	typmod, err := readEmbeddingDimensions(ctx, db)
	if err != nil {
		return nil, err
	}
	if err = validateDenseRecipe(r.DenseRecipe, running, typmod); err != nil {
		return nil, err
	}
	if err = validateRelationOrder(ctx, db); err != nil {
		return nil, err
	}
	ancestors, allAncestors, refs, err := loadTaxonomyAncestors(ctx, db, r.SchemaVersion)
	if err != nil {
		return nil, err
	}
	engine := &Engine{db: db, embedder: embedder, queryRecipe: running, release: r, options: options, taxonomyAncestors: ancestors, taxonomyAllAncestors: allAncestors, taxonomyRefs: refs, sparse: &sparseLifecycle{}}
	engine.numberSegments, err = engine.loadNumberSegments(ctx)
	if err != nil {
		return nil, err
	}
	engine.sparse.init()
	return engine, nil
}

func loadTaxonomyAncestors(ctx context.Context, db *pgxpool.Pool, schemaVersion int) (map[string][]string, map[string][]string, map[string]NodeRef, error) {
	ancestors := map[string][]string{}
	refs := map[string]NodeRef{}
	if schemaVersion < 5 {
		return ancestors, ancestors, refs, nil
	}
	rows, err := db.Query(ctx, `SELECT id,COALESCE(parent_id,0),level,code,status,path::text,provision_count FROM taxonomy_node ORDER BY id`)
	if err != nil {
		return nil, nil, nil, databaseFailure("load taxonomy ancestry failed", err)
	}
	defer rows.Close()
	var nodes []taxonomyGraphNode
	for rows.Next() {
		var node taxonomyGraphNode
		if err = rows.Scan(&node.id, &node.parentID, &node.level, &node.code, &node.status, &node.path, &node.provisionCount); err != nil {
			return nil, nil, nil, databaseFailure("scan taxonomy ancestry failed", err)
		}
		nodes = append(nodes, node)
		if node.status == "active" && node.provisionCount > 0 {
			refs[node.code] = NodeRef{Level: node.level}
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, nil, databaseFailure("read taxonomy ancestry failed", err)
	}
	allAncestors, err := taxonomyAllAncestorIndex(nodes)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("invalid taxonomy ancestry: %w", err)
	}
	ancestors = servedTaxonomyAncestors(allAncestors, refs)
	return ancestors, allAncestors, refs, nil
}

func servedTaxonomyAncestors(allAncestors map[string][]string, refs map[string]NodeRef) map[string][]string {
	ancestors := make(map[string][]string, len(refs))
	for code := range refs {
		ancestors[code] = allAncestors[code]
	}
	return ancestors
}

type dimensionReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readEmbeddingDimensions(ctx context.Context, db dimensionReader) (int, error) {
	var typmod int
	err := db.QueryRow(ctx, `SELECT atttypmod FROM pg_attribute WHERE attrelid = 'public.chunk'::regclass AND attname = 'embedding' AND NOT attisdropped`).Scan(&typmod)
	if err != nil {
		return 0, databaseFailure("read embedding dimensions failed", err)
	}
	return typmod, nil
}

func validHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
func validObject(b []byte) bool {
	var v map[string]json.RawMessage
	return json.Unmarshal(b, &v) == nil && v != nil
}

func (e *Engine) QueryGate() string { return e.release.RetrievalRecipe.QueryGate }

func (e *Engine) Release() Release {
	r := e.release
	r.ChunkRecipe = append(json.RawMessage(nil), r.ChunkRecipe...)
	r.EvaluationSummary = append(json.RawMessage(nil), r.EvaluationSummary...)
	if r.RetrievalRecipe.Abstention.Threshold != nil {
		v := *r.RetrievalRecipe.Abstention.Threshold
		r.RetrievalRecipe.Abstention.Threshold = &v
	}
	return r
}

func (e *Engine) deadline() time.Duration {
	if e.options.Profile == "evaluation" {
		return 60 * time.Second
	}
	return 2 * time.Second
}
