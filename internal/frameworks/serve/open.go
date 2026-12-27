package serve

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context, db *pgxpool.Pool, embedder retrieval.Embedder, options Options) (*Engine, error) {
	return openWithPartitionLimit(ctx, db, embedder, options, partitionMemoryLimit)
}

func openWithPartitionLimit(ctx context.Context, db *pgxpool.Pool, embedder retrieval.Embedder, options Options, limit int64) (*Engine, error) {
	if options.Pair.registry == nil || options.ParserTable == nil || db == nil || embedder == nil || len(options.CursorKey) < 32 || limit <= 0 || limit > partitionMemoryLimit {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	e := &Engine{db: db, embedder: embedder, key: append([]byte(nil), options.CursorKey...), partitionLimit: limit}
	row, err := releaserow.ReadListed(ctx, db, options.ParserTable, releaserow.Recipes, options.Pair.registry)
	if err != nil || !options.Pair.accepts(row.Pair()) {
		return nil, ErrUnavailable
	}
	if schema.CheckSchema(ctx, db, row.SchemaVersion) != nil {
		return nil, ErrUnavailable
	}
	e.release = row.Rel
	e.bodyBlocks = schema.StoresBodyBlocks(row.SchemaVersion)
	e.dense, e.lexical, e.recipe = row.Index.Dense, row.Index.Lexical, recipe(row.Index.Retrieval)
	running, err := embedder.Recipe(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	for _, table := range []string{"public.body_chunk", "public.public_chunk"} {
		var dimensions int
		err = db.QueryRow(ctx, `SELECT atttypmod FROM pg_attribute WHERE attrelid=$1::regclass AND attname='embedding' AND NOT attisdropped`, table).Scan(&dimensions)
		if err != nil || retrieval.ValidateDenseRecipe(e.dense, running, dimensions) != nil {
			return nil, ErrUnavailable
		}
	}
	if err = e.loadVersions(ctx); err != nil {
		return nil, err
	}
	if err = e.bindValidatedCitationSchemes(row.Recipes[1], options.ParserTable); err != nil {
		return nil, err
	}
	if err = e.validateFamilies(); err != nil {
		return nil, err
	}
	if err = e.loadPartitions(ctx); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Engine) bindCitationSchemes(raw []byte, table parse.Table) error {
	if _, err := steprecipe.DecodeStep("parse", raw, table); err != nil {
		return ErrUnavailable
	}
	return e.bindValidatedCitationSchemes(raw, table)
}
func (e *Engine) bindValidatedCitationSchemes(raw []byte, table parse.Table) error {
	var recipe struct {
		Parameters struct {
			Parsers []steprecipe.Binding `json:"parsers"`
		} `json:"parameters"`
	}
	if json.Unmarshal(raw, &recipe) != nil {
		return ErrUnavailable
	}
	bindings := map[string]bool{}
	for _, binding := range recipe.Parameters.Parsers {
		entry, ok := table.Requirements(binding.ID)
		if !ok {
			return ErrUnavailable
		}
		if entry.CitationScheme == "cis-benchmark" {
			bindings[binding.ID] = true
		}
	}
	matched := map[string]bool{}
	var benchmarkVersions []int
	for i, v := range e.versions {
		id, entry, known, err := table.CISBenchmarkEdition(v.info.Code, v.info.Version)
		if err != nil {
			return ErrUnavailable
		}
		if !known {
			continue
		}
		if !bindings[id] || matched[id] {
			return ErrUnavailable
		}
		amends := ""
		if v.info.Lineage.Amends != "" {
			h, parseErr := parseHandle(v.info.Lineage.Amends)
			if parseErr != nil || h.code != v.info.Code || h.citation != "" {
				return ErrUnavailable
			}
			amends = h.version
		}
		if table.ValidateCISFrameworkBinding(id, v.info.Code, v.info.Version, entry.CitationScheme, v.info.Access, amends, v.info.Lineage.Supersedes, v.ordinal, nil) != nil {
			return ErrUnavailable
		}
		matched[id] = true
		benchmarkVersions = append(benchmarkVersions, i)
	}
	if len(matched) != len(bindings) {
		return ErrUnavailable
	}
	for _, i := range benchmarkVersions {
		e.versions[i].cisBenchmark = true
	}
	return nil
}

func SupportsStepVersion(name string, version int) bool {
	return slices.Contains(steprecipe.StepVersions(name), version)
}

func validStep(raw []byte, name string, table parse.Table) bool {
	_, err := steprecipe.DecodeStep(name, raw, table)
	return err == nil
}

func (e *Engine) loadVersions(ctx context.Context) error {
	rows, err := e.db.Query(ctx, `SELECT v.id,v.framework_code,v.version,f.name,f.publisher,v.access,f.aliases,v.ordinal,
 coalesce('fw:'||s.framework_code||':'||s.version,''),coalesce('fw:'||a.framework_code||':'||a.version,''),
 CASE WHEN isfinite(v.released) THEN to_char(v.released,'YYYY-MM-DD') ELSE v.released::text END
 FROM framework_version v JOIN framework f ON f.code=v.framework_code
 LEFT JOIN framework_version s ON s.id=v.supersedes_id LEFT JOIN framework_version a ON a.id=v.amends_id
 ORDER BY v.framework_code COLLATE "C",v.released DESC,v.ordinal DESC`)
	if err != nil {
		return ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var v version
		if rows.Scan(&v.id, &v.info.Code, &v.info.Version, &v.info.Name, &v.info.Publisher, &v.info.Access, &v.aliases, &v.ordinal, &v.info.Lineage.Supersedes, &v.info.Lineage.Amends, &v.released) != nil {
			return ErrUnavailable
		}
		switch v.released {
		case "infinity":
			return ErrUnavailable
		case "-infinity":
			v.released = ""
		}
		v.handle = "fw:" + v.info.Code + ":" + v.info.Version
		v.position = 1
		if last := len(e.versions) - 1; last >= 0 && e.versions[last].info.Code == v.info.Code {
			v.position = e.versions[last].position + 1
		}
		e.versions = append(e.versions, v)
	}
	if rows.Err() != nil {
		return ErrUnavailable
	}
	return nil
}
