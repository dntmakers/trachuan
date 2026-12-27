package frameworks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func digestOf(sql string) string {
	sum := sha256.Sum256([]byte(sql))
	return hex.EncodeToString(sum[:])
}

func TestSchemaVersions_ReadersTakeTwoAndThree(t *testing.T) {
	require.Equal(t, 2, SchemaVersion)
	require.Equal(t, []int{2, 3}, SupportedSchemaVersions())
	require.True(t, slices.Contains(SupportedSchemaVersions(), SchemaVersion))
}

func TestSchemaSHA256_PinsEachVersion(t *testing.T) {
	for version, want := range map[int]string{
		2: "b23a9a9635b510c24a9ec23bcc28249d069d3e6b0d3b864e6f0a3712ad8ea351",
		3: "766c367768bbca7716dc385000b5ed219234d0c1e541e47c2e1a44ea13827fd0",
	} {
		got, err := SchemaSHA256(version, 1024)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestTablesSQL_SchemaThreeAddsOnlyBodyBlocks(t *testing.T) {
	two, err := TablesSQL(2, 1024)
	require.NoError(t, err)
	require.NotContains(t, two, "body_blocks")
	three, err := TablesSQL(3, 1024)
	require.NoError(t, err)
	require.NotContains(t, three, "{{")
	column := ",\n body_blocks jsonb CONSTRAINT control_text_body_blocks_check CHECK (jsonb_typeof(body_blocks) = 'array')"
	require.Equal(t, 1, strings.Count(three, column))
	require.Equal(t, two, strings.Replace(strings.Replace(three, column, "", 1), "CHECK (schema_version = 3)", "CHECK (schema_version = 2)", 1))
}

func TestSchemaFacts_NameTheVersionDistinguishingDDL(t *testing.T) {
	two, err := schemaFacts(2)
	require.NoError(t, err)
	require.Equal(t, []string{
		"mapping_evidence column text_source text false",
		"mapping_evidence constraint mapping_evidence_text_source_check CHECK ((text_source = ANY (ARRAY['ocr'::text, 'ocr_agent_corrected'::text]))) true",
		"release constraint release_schema_version_check CHECK ((schema_version = 2)) true",
		"source_file column text_source text true",
		"source_file constraint source_file_text_source_check CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text, 'ocr_agent_corrected'::text]))) true",
	}, two)
	three, err := schemaFacts(3)
	require.NoError(t, err)
	require.Equal(t, append([]string{
		"control_text column body_blocks jsonb false",
		"control_text constraint control_text_body_blocks_check CHECK ((jsonb_typeof(body_blocks) = 'array'::text)) true",
	}, two[0], two[1], "release constraint release_schema_version_check CHECK ((schema_version = 3)) true", two[3], two[4]), three)
}

type factsRecorder struct{ statements []string }

func (r *factsRecorder) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	r.statements = append(r.statements, sql)
	return nil, errors.New("recorded")
}

func TestCheckSchema_ReadsTheBlockFactsOnEverySchema(t *testing.T) {
	recorder := &factsRecorder{}
	for _, version := range SupportedSchemaVersions() {
		require.Error(t, CheckSchema(context.Background(), recorder, version))
		guard, err := guardSQL(version)
		require.NoError(t, err)
		require.Contains(t, guard, recorder.statements[len(recorder.statements)-1])
	}
	require.Len(t, recorder.statements, len(SupportedSchemaVersions()))
	for _, statement := range recorder.statements {
		require.Equal(t, recorder.statements[0], statement)
		require.Contains(t, statement, "r.relname='control_text' AND a.attname='body_blocks'")
		require.Contains(t, statement, "c.conname='control_text_body_blocks_check'")
	}
}

func TestApplyVersion_LocksAndGuardsBeforeDDLInOneStatement(t *testing.T) {
	for _, version := range SupportedSchemaVersions() {
		db := &recordingDB{}
		require.NoError(t, ApplyVersion(context.Background(), db, version, 1024))
		require.Len(t, db.statements, 2)
		tables := db.statements[0]
		lockSQL := "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('trachuan frameworks schema',0));\n"
		lock := strings.Index(tables, "pg_advisory_xact_lock(")
		guard := strings.Index(tables, "DO $guard$")
		ddl := strings.Index(tables, "CREATE TABLE")
		require.True(t, strings.HasPrefix(tables, lockSQL) && lock < guard && guard < ddl, "lock, guard and DDL order")
		require.True(t, strings.HasPrefix(db.statements[1], lockSQL), "index DDL uses the apply lock")
		require.NotContains(t, tables, "BEGIN;")
		require.NotContains(t, tables, "COMMIT")
		facts, err := schemaFacts(version)
		require.NoError(t, err)
		for _, fact := range facts {
			require.Contains(t, tables[guard:ddl], "'"+strings.ReplaceAll(fact, "'", "''")+"'")
		}
		failing := &recordingDB{failAt: 1, err: errors.New("synthetic guard refusal")}
		require.ErrorContains(t, ApplyVersion(context.Background(), failing, version, 1024), "synthetic guard refusal")
		require.Len(t, failing.statements, 1)
	}
}

func TestTablesSQL_RendersSchemaTwoConstraints(t *testing.T) {
	two, err := TablesSQL(2, 1024)
	require.NoError(t, err)
	require.NotContains(t, two, "{{")
	require.Contains(t, two, "CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected')),")
	require.Contains(t, two, "CONSTRAINT release_schema_version_check CHECK (schema_version = 2),")
	require.Contains(t, two, "CREATE TABLE IF NOT EXISTS mapping_law_basis (")
	require.Contains(t, two, "kind text COLLATE \"C\" NOT NULL CONSTRAINT control_mapping_kind_check")
	require.Contains(t, two, "CONSTRAINT control_mapping_law_basis_fkey FOREIGN KEY (law_country) REFERENCES mapping_law_basis(country)")
	_, table, ok := strings.Cut(two, "CREATE TABLE IF NOT EXISTS mapping_evidence (")
	require.True(t, ok)
	evidence, _, _ := strings.Cut(table, "\n);")
	require.Contains(t, evidence, "\n kind text COLLATE \"C\" NOT NULL,")
	require.Contains(t, evidence, "\n text_source text CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected'))")
	require.Contains(t, evidence, "CONSTRAINT mapping_evidence_mapping_fkey FOREIGN KEY (mapping_id,kind) REFERENCES control_mapping(id,kind)")
	require.Contains(t, evidence, "CONSTRAINT mapping_evidence_law_check CHECK")
	require.NotContains(t, evidence, "text_source text NOT NULL")
	idxTwo, err := IndexesSQL(2)
	require.NoError(t, err)
	require.NotContains(t, idxTwo, "{{")
	require.Contains(t, idxTwo, "control_mapping_control_key")
	require.Contains(t, idxTwo, "control_mapping_law_key")
	require.Contains(t, idxTwo, "control_mapping_from")
	require.Contains(t, idxTwo, "control_mapping_version_pair")
}

func TestSchemaSHA256_MatchesAppliedDDL(t *testing.T) {
	for _, version := range SupportedSchemaVersions() {
		db := &recordingDB{}
		require.NoError(t, ApplyVersion(context.Background(), db, version, 1024))
		want, hashErr := SchemaSHA256(version, 1024)
		require.NoError(t, hashErr)
		ddl, renderErr := rendered(version, 1024)
		require.NoError(t, renderErr)
		indexes, indexErr := IndexesSQL(version)
		require.NoError(t, indexErr)
		guard, guardErr := guardSQL(version)
		require.NoError(t, guardErr)
		lockSQL := "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('trachuan frameworks schema',0));\n"
		require.Equal(t, []string{lockSQL + guard + "\n" + ddl, lockSQL + indexes}, db.statements)
		appliedDDL := strings.TrimPrefix(db.statements[0], lockSQL+guard+"\n") + strings.TrimPrefix(db.statements[1], lockSQL)
		require.Equal(t, want, digestOf(appliedDDL))
	}
}

func TestSchemaVersions_UnknownVersionsNeverReachDatabase(t *testing.T) {
	for _, version := range []int{-1, 0, 1, 4} {
		db := &recordingDB{}
		require.ErrorIs(t, ApplyVersion(context.Background(), db, version, 1024), ErrUnsupportedSchemaVersion)
		require.ErrorIs(t, ApplyTablesVersion(context.Background(), db, version, 1024), ErrUnsupportedSchemaVersion)
		require.Empty(t, db.statements)
		_, err := TablesSQL(version, 1024)
		require.ErrorIs(t, err, ErrUnsupportedSchemaVersion)
		_, err = ExecutableSQL(version)
		require.ErrorIs(t, err, ErrUnsupportedSchemaVersion)
		_, err = IndexesSQL(version)
		require.ErrorIs(t, err, ErrUnsupportedSchemaVersion)
		require.ErrorIs(t, ApplyIndexesVersion(context.Background(), db, version), ErrUnsupportedSchemaVersion)
		require.Empty(t, db.statements)
		_, err = SchemaSHA256(version, 1024)
		require.ErrorIs(t, err, ErrUnsupportedSchemaVersion)
		_, err = schemaFacts(version)
		require.ErrorIs(t, err, ErrUnsupportedSchemaVersion)
		require.ErrorIs(t, CheckSchema(context.Background(), nil, version), ErrUnsupportedSchemaVersion)
	}
	_, err := TablesSQL(2, 768)
	require.True(t, errors.Is(err, ErrUnsupportedDimensions))
}

func TestApply_WritesTheDefaultVersion(t *testing.T) {
	applied, versioned := &recordingDB{}, &recordingDB{}
	require.NoError(t, Apply(context.Background(), applied, 1024))
	require.NoError(t, ApplyVersion(context.Background(), versioned, SchemaVersion, 1024))
	require.Equal(t, versioned.statements, applied.statements)
	tables := &recordingDB{}
	require.NoError(t, ApplyTables(context.Background(), tables, 1024))
	require.Equal(t, versioned.statements[:1], tables.statements)
}
