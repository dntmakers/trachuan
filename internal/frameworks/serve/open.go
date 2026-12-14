package serve

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"time"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context, db *pgxpool.Pool, embedder retrieval.Embedder, options Options) (*Engine, error) {
	return openWithPartitionLimit(ctx, db, embedder, options, partitionMemoryLimit)
}

func openWithPartitionLimit(ctx context.Context, db *pgxpool.Pool, embedder retrieval.Embedder, options Options, limit int64) (*Engine, error) {
	if db == nil || embedder == nil || len(options.CursorKey) < 32 || limit <= 0 || limit > partitionMemoryLimit {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	e := &Engine{db: db, embedder: embedder, key: append([]byte(nil), options.CursorKey...), partitionLimit: limit}
	var kind string
	var schemaVersion int
	var sealed bool
	var dense, lex, retrievalRecipe []byte
	var steps [5]json.RawMessage
	err := db.QueryRow(ctx, `SELECT kind,rel,schema_version,versions_sealed,dense_recipe,lexical_recipe,retrieval_recipe,
 chunk_recipe,snapshot_recipe,parse_recipe,relate_recipe,embed_recipe FROM release WHERE singleton`).Scan(
		&kind, &e.release, &schemaVersion, &sealed, &dense, &lex, &retrievalRecipe, &steps[0], &steps[1], &steps[2], &steps[3], &steps[4])
	if err != nil || validateIdentity(kind, e.release, schemaVersion, sealed) != nil {
		return nil, ErrUnavailable
	}
	if schema.CheckSchema(ctx, db, schemaVersion) != nil {
		return nil, ErrUnavailable
	}
	if decodeRecipe(dense, &e.dense) != nil || decodeRecipe(lex, &e.lexical) != nil || decodeRecipe(retrievalRecipe, &e.recipe) != nil || e.recipe.validate() != nil || e.lexical != lexical.Recipe1() {
		return nil, ErrUnavailable
	}
	for i, name := range []string{"chunk", "snapshot", "parse", "relate", "embed"} {
		if !validStep(steps[i], name) {
			return nil, ErrUnavailable
		}
	}
	var snapshot, parseStep struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(steps[1], &snapshot) != nil || json.Unmarshal(steps[2], &parseStep) != nil || !steprecipe.ValidPair(snapshot.Version, parseStep.Version) {
		return nil, ErrUnavailable
	}
	running, err := embedder.Recipe(ctx)
	if err != nil || e.dense.Document != embedding.DocumentRecipe1() || e.dense.Query != embedding.QueryRecipe1() {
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
	if err = e.bindCitationSchemes(steps[2]); err != nil {
		return nil, err
	}
	if err = e.loadPartitions(ctx); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Engine) bindCitationSchemes(raw []byte) error {
	if steprecipe.ValidateParseRecipe(raw) != nil {
		return ErrUnavailable
	}
	var recipe struct {
		Parameters struct {
			Parsers []steprecipe.Binding `json:"parsers"`
		} `json:"parameters"`
	}
	if json.Unmarshal(raw, &recipe) != nil {
		return ErrUnavailable
	}
	bindings := map[string]bool{}
	table := parse.Default()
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
		if !bindings[id] || matched[id] || (entry.FirstEdition && v.info.Lineage.Supersedes != "") {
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
		framework := registry.Framework{Code: v.info.Code, Version: v.info.Version, Amends: amends, Ordinal: v.ordinal, Parser: id, Access: v.info.Access, CitationScheme: entry.CitationScheme}
		if framework.ValidateParserBinding(table) != nil {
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

func validateIdentity(kind, rel string, schemaVersion int, sealed bool) error {
	if kind != "frameworks" || !slices.Contains(schema.SupportedSchemaVersions(), schemaVersion) || !sealed || !regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`).MatchString(rel) {
		return ErrUnavailable
	}
	return nil
}

func SupportsStepVersion(name string, version int) bool {
	accepted := map[string][]int{
		"chunk": {1}, "snapshot": {2, 3, 4}, "parse": {steprecipe.ParseVersion, 6, 7}, "relate": {4, 5, 6}, "embed": {1},
	}
	for _, supported := range accepted[name] {
		if version == supported {
			return true
		}
	}
	return false
}

func validStep(raw []byte, name string) bool {
	var step struct {
		Name       string          `json:"name"`
		Version    int             `json:"version"`
		Parameters json.RawMessage `json:"parameters"`
	}
	if decodeRecipe(raw, &step) != nil || step.Name != name || len(step.Parameters) == 0 || string(step.Parameters) == "null" {
		return false
	}
	var params map[string]json.RawMessage
	if json.Unmarshal(step.Parameters, &params) != nil || params == nil {
		return false
	}
	if !SupportsStepVersion(name, step.Version) {
		return false
	}
	if name == "snapshot" {
		return steprecipe.ValidateSnapshotRecipe(raw) == nil
	}
	if name == "parse" {
		return steprecipe.ValidateParseRecipe(raw) == nil
	}
	if name == "chunk" {
		var schemaName string
		var limit, prefix int
		return json.Unmarshal(params["schema"], &schemaName) == nil && schemaName == "chunks/1" &&
			json.Unmarshal(params["limit"], &limit) == nil && limit == 512 &&
			json.Unmarshal(params["prefix_format_version"], &prefix) == nil && prefix == 1
	}
	return true
}

func (e *Engine) loadVersions(ctx context.Context) error {
	rows, err := e.db.Query(ctx, `SELECT v.id,v.framework_code,v.version,f.name,f.publisher,v.access,f.aliases,v.ordinal,
 coalesce('fw:'||s.framework_code||':'||s.version,''),coalesce('fw:'||a.framework_code||':'||a.version,'')
 FROM framework_version v JOIN framework f ON f.code=v.framework_code
 LEFT JOIN framework_version s ON s.id=v.supersedes_id LEFT JOIN framework_version a ON a.id=v.amends_id
 ORDER BY v.framework_code COLLATE "C",v.released DESC,v.ordinal DESC`)
	if err != nil {
		return ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var v version
		if rows.Scan(&v.id, &v.info.Code, &v.info.Version, &v.info.Name, &v.info.Publisher, &v.info.Access, &v.aliases, &v.ordinal, &v.info.Lineage.Supersedes, &v.info.Lineage.Amends) != nil {
			return ErrUnavailable
		}
		v.handle = "fw:" + v.info.Code + ":" + v.info.Version
		e.versions = append(e.versions, v)
	}
	if rows.Err() != nil {
		return ErrUnavailable
	}
	return nil
}
