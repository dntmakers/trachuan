package releaserow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5"
)

type Queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type Projection int

const (
	Recipes Projection = iota
	Evaluation
	Metadata
	Ordered
)

var (
	ErrIdentity = errors.New("invalid frameworks release identity")
	ErrSchema   = errors.New("unsupported schema version")
	ErrSteps    = errors.New("invalid frameworks step recipes")
	ErrIndex    = errors.New("invalid frameworks index recipes")
	ErrPair     = errors.New("unlisted frameworks embedding pair")
	releaseName = regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`)
)

type Row struct {
	Rel           string
	SchemaVersion int
	Steps         [5]steprecipe.Step
	Index         steprecipe.Index
	Recipes       [5]json.RawMessage
	Retrieval     json.RawMessage
	InputHashes   [5]string
	JSON          json.RawMessage
}

func (r *Row) Pair() embedding.PairHashes {
	return embedding.PairHashes{Document: r.Index.Dense.DocumentHash, Query: r.Index.Dense.QueryHash}
}

const columns = `SELECT singleton,kind,rel,schema_version,versions_sealed,
 snapshot_recipe,parse_recipe,relate_recipe,chunk_recipe,embed_recipe,
 dense_recipe,lexical_recipe,retrieval_recipe`

func Read(ctx context.Context, db Queryer, table parse.Table, projection Projection) (*Row, error) {
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return nil, fmt.Errorf("load embedding registry: %w", err)
	}
	return ReadListed(ctx, db, table, projection, registry)
}

func ReadListed(ctx context.Context, db Queryer, table parse.Table, projection Projection, registry *embedding.Registry) (*Row, error) {
	if registry == nil {
		return nil, errors.New("missing embedding registry")
	}
	var row Row
	var singleton, sealed bool
	var kind string
	var dense, lex json.RawMessage
	var countsMatch bool
	query := columns
	source := ` FROM public.release r`
	dest := []any{&singleton, &kind, &row.Rel, &row.SchemaVersion, &sealed}
	for i := range row.Recipes {
		dest = append(dest, &row.Recipes[i])
	}
	dest = append(dest, &dense, &lex, &row.Retrieval)
	switch projection {
	case Recipes:
	case Evaluation:
		query += `,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count=(SELECT count(*) FROM public.framework) AND version_count=(SELECT count(*) FROM public.framework_version) AND control_count=(SELECT count(*) FROM public.control)`
		for i := range row.InputHashes {
			dest = append(dest, &row.InputHashes[i])
		}
		dest = append(dest, &countsMatch)
	case Metadata:
		query += `,to_jsonb(r)-'singleton'`
		dest = append(dest, &row.JSON)
	case Ordered:
		query += `,to_jsonb(r)`
		source = ` FROM (` + columns + `,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count,version_count,control_count FROM public.release) r`
		dest = append(dest, &row.JSON)
	default:
		return nil, errors.New("invalid frameworks release projection")
	}
	rows, err := db.Query(ctx, query+source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return nil, err
		}
		return nil, pgx.ErrNoRows
	}
	if err = rows.Scan(dest...); err != nil {
		return nil, err
	}
	if rows.Next() {
		return nil, pgx.ErrTooManyRows
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !singleton || projection == Evaluation && !countsMatch {
		return nil, ErrIdentity
	}
	if err = validateIdentity(kind, row.Rel, row.SchemaVersion, sealed); err != nil {
		return nil, err
	}
	if row.Index, err = steprecipe.DecodeIndex(dense, lex, row.Retrieval); err != nil {
		return nil, ErrIndex
	}
	if row.Steps, err = steprecipe.DecodeSteps(row.Recipes, table, row.Index.Dense.Document); err != nil {
		return nil, ErrSteps
	}
	if err = validateCombination(row.SchemaVersion, row.Steps); err != nil {
		return nil, err
	}
	if _, listed := registry.Lookup(row.Pair()); !listed {
		return nil, ErrPair
	}
	return &row, nil
}

func validateCombination(schemaVersion int, steps [5]steprecipe.Step) error {
	record, _ := steps[1].Parameters["schema"].(string)
	c := steprecipe.Combination{Schema: schemaVersion, Snapshot: steps[0].Version, Parse: steps[1].Version, Record: record}
	if !c.Valid() {
		return ErrSteps
	}
	return nil
}

func validateIdentity(kind, rel string, schemaVersion int, sealed bool) error {
	if kind != "frameworks" || !sealed || !releaseName.MatchString(rel) {
		return ErrIdentity
	}
	if !slices.Contains(schema.SupportedSchemaVersions(), schemaVersion) {
		return ErrSchema
	}
	return nil
}
