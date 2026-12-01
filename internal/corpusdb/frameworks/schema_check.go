package frameworks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

var ErrSchemaMismatch = errors.New("frameworks tables do not match the schema version")

type Querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

const schemaFactsSQL = `SELECT r.relname||' column '||a.attname||' '||pg_catalog.format_type(a.atttypid,a.atttypmod)
 ||CASE WHEN a.attcollation=t.typcollation THEN '' ELSE ' COLLATE '||a.attcollation::regcollation END||' '||a.attnotnull
 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class r ON r.oid=a.attrelid JOIN pg_catalog.pg_type t ON t.oid='text'::regtype
 WHERE r.relnamespace='public'::regnamespace AND r.relname IN ('source_file','mapping_evidence')
 AND a.attname='text_source' AND a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT r.relname||' constraint '||c.conname||' '||pg_catalog.pg_get_constraintdef(c.oid)||' '||c.convalidated
 FROM pg_catalog.pg_constraint c JOIN pg_catalog.pg_class r ON r.oid=c.conrelid
 WHERE r.relnamespace='public'::regnamespace AND c.contype='c'
 AND c.conname IN ('source_file_text_source_check','mapping_evidence_text_source_check','release_schema_version_check')`

func schemaFacts(version int) ([]string, error) {
	ddl, err := ddlFor(version)
	if err != nil {
		return nil, err
	}
	facts := []string{
		"release constraint release_schema_version_check CHECK ((schema_version = " + strconv.Itoa(version) + ")) true",
		"source_file column text_source text true",
		"source_file constraint source_file_text_source_check " + textCheck(ddl.textSources) + " true",
	}
	if len(ddl.evidenceTextSources) > 0 {
		facts = append(facts, "mapping_evidence column text_source text false",
			"mapping_evidence constraint mapping_evidence_text_source_check "+textCheck(ddl.evidenceTextSources)+" true")
	}
	slices.Sort(facts)
	return facts, nil
}

func textCheck(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = "'" + value + "'::text"
	}
	return "CHECK ((text_source = ANY (ARRAY[" + strings.Join(quoted, ", ") + "])))"
}

func CheckSchema(ctx context.Context, db Querier, version int) error {
	want, err := schemaFacts(version)
	if err != nil {
		return err
	}
	rows, err := db.Query(ctx, schemaFactsSQL)
	if err != nil {
		return fmt.Errorf("read frameworks schema facts: %w", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("read frameworks schema facts: %w", err)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		return fmt.Errorf("frameworks schema version %d: %w", version, ErrSchemaMismatch)
	}
	return nil
}

func guardSQL(version int) (string, error) {
	facts, err := schemaFacts(version)
	if err != nil {
		return "", err
	}
	literals := make([]string, len(facts))
	for i, fact := range facts {
		literals[i] = "'" + strings.ReplaceAll(fact, "'", "''") + "'"
	}
	return `DO $guard$
BEGIN
 IF to_regclass('public.release') IS NULL AND to_regclass('public.source_file') IS NULL AND to_regclass('public.mapping_evidence') IS NULL THEN
  RETURN;
 END IF;
 IF ARRAY(SELECT fact FROM (` + schemaFactsSQL + `) facts(fact) ORDER BY fact COLLATE "C") IS DISTINCT FROM ARRAY[` + strings.Join(literals, ",") + `]::text[] THEN
  RAISE EXCEPTION 'frameworks tables belong to another schema version' USING ERRCODE='42P07';
 END IF;
END
$guard$;`, nil
}
