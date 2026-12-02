package frameworks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func digestOf(sql string) string {
	sum := sha256.Sum256([]byte(sql))
	return hex.EncodeToString(sum[:])
}

func TestSchemaVersions_BuildWritesOneAndReadersSupportTwo(t *testing.T) {
	require.Equal(t, 1, SchemaVersion)
	require.Equal(t, []int{1, 2}, SupportedSchemaVersions())
	require.True(t, slices.Contains(SupportedSchemaVersions(), SchemaVersion))
}

func TestSchemaFacts_NameTheVersionDistinguishingDDL(t *testing.T) {
	one, err := schemaFacts(1)
	require.NoError(t, err)
	require.Equal(t, []string{
		"release constraint release_schema_version_check CHECK ((schema_version = 1)) true",
		"source_file column text_source text true",
		"source_file constraint source_file_text_source_check CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text]))) true",
	}, one)
	two, err := schemaFacts(2)
	require.NoError(t, err)
	require.Equal(t, []string{
		"mapping_evidence column text_source text false",
		"mapping_evidence constraint mapping_evidence_text_source_check CHECK ((text_source = ANY (ARRAY['ocr'::text, 'ocr_agent_corrected'::text]))) true",
		"release constraint release_schema_version_check CHECK ((schema_version = 2)) true",
		"source_file column text_source text true",
		"source_file constraint source_file_text_source_check CHECK ((text_source = ANY (ARRAY['structured'::text, 'pdf_text'::text, 'ocr'::text, 'ocr_agent_corrected'::text]))) true",
	}, two)
}

func TestApplyVersion_LocksAndGuardsBeforeDDLInOneStatement(t *testing.T) {
	for _, version := range SupportedSchemaVersions() {
		db := &recordingDB{}
		require.NoError(t, ApplyVersion(context.Background(), db, version, 1024))
		require.Len(t, db.statements, 2)
		tables := db.statements[0]
		lock := strings.Index(tables, "pg_advisory_xact_lock(")
		guard := strings.Index(tables, "DO $guard$")
		ddl := strings.Index(tables, "CREATE TABLE")
		require.True(t, strings.HasPrefix(tables, "SELECT pg_catalog.pg_advisory_xact_lock(") && lock < guard && guard < ddl, "lock, guard and DDL order")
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

func TestTablesSQL_RendersVersionedConstraints(t *testing.T) {
	one, err := TablesSQL(1, 1024)
	require.NoError(t, err)
	two, err := TablesSQL(2, 1024)
	require.NoError(t, err)
	require.NotContains(t, one, "{{")
	require.NotContains(t, two, "{{")
	require.Contains(t, one, "CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr')),")
	require.Contains(t, two, "CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected')),")
	require.Contains(t, one, "CONSTRAINT release_schema_version_check CHECK (schema_version = 1),")
	require.Contains(t, two, "CONSTRAINT release_schema_version_check CHECK (schema_version = 2),")
	require.NotContains(t, one, "ocr_agent_corrected")
	require.NotContains(t, one, "mapping_law_basis")
	require.NotContains(t, one, "law_country")
	require.Contains(t, two, "CREATE TABLE IF NOT EXISTS mapping_law_basis (")
	require.Contains(t, two, "kind text COLLATE \"C\" NOT NULL CONSTRAINT control_mapping_kind_check")
	require.Contains(t, two, "CONSTRAINT control_mapping_law_basis_fkey FOREIGN KEY (law_country) REFERENCES mapping_law_basis(country)")
	evidence := func(sql string) string {
		_, table, ok := strings.Cut(sql, "CREATE TABLE IF NOT EXISTS mapping_evidence (")
		require.True(t, ok)
		table, _, _ = strings.Cut(table, "\n);")
		return table
	}
	require.NotContains(t, evidence(one), "text_source")
	require.NotContains(t, evidence(one), "mapping_evidence_law_check")
	require.Contains(t, evidence(two), "\n kind text COLLATE \"C\" NOT NULL,")
	require.Contains(t, evidence(two), "\n text_source text CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected'))")
	require.Contains(t, evidence(two), "CONSTRAINT mapping_evidence_mapping_fkey FOREIGN KEY (mapping_id,kind) REFERENCES control_mapping(id,kind)")
	require.Contains(t, evidence(two), "CONSTRAINT mapping_evidence_law_check CHECK")
	require.NotContains(t, evidence(two), "text_source text NOT NULL")
	idxOne, err := IndexesSQL(1)
	require.NoError(t, err)
	idxTwo, err := IndexesSQL(2)
	require.NoError(t, err)
	require.NotContains(t, idxOne, "{{")
	require.NotContains(t, idxTwo, "{{")
	require.NotContains(t, idxOne, "control_mapping_control_key")
	require.Contains(t, idxTwo, "control_mapping_control_key")
	require.Contains(t, idxTwo, "control_mapping_law_key")
	require.Contains(t, idxTwo, "control_mapping_from")
	require.Contains(t, idxTwo, "control_mapping_version_pair")
}

func TestSchemaSHA256_DiffersByVersion(t *testing.T) {
	one, err := SchemaSHA256(1, 1024)
	require.NoError(t, err)
	two, err := SchemaSHA256(2, 1024)
	require.NoError(t, err)
	require.NotEqual(t, one, two)
	for _, version := range SupportedSchemaVersions() {
		db := &recordingDB{}
		require.NoError(t, ApplyVersion(context.Background(), db, version, 1024))
		want, hashErr := SchemaSHA256(version, 1024)
		require.NoError(t, hashErr)
		ddl, renderErr := rendered(version, 1024)
		require.NoError(t, renderErr)
		require.True(t, strings.HasSuffix(db.statements[0], ddl))
		require.Equal(t, want, digestOf(ddl+db.statements[1]))
	}
}

func TestSchemaVersions_UnknownVersionsNeverReachDatabase(t *testing.T) {
	for _, version := range []int{-1, 0, 3} {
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

func TestApply_WritesTheBuildVersion(t *testing.T) {
	applied, versioned := &recordingDB{}, &recordingDB{}
	require.NoError(t, Apply(context.Background(), applied, 1024))
	require.NoError(t, ApplyVersion(context.Background(), versioned, SchemaVersion, 1024))
	require.Equal(t, versioned.statements, applied.statements)
	tables := &recordingDB{}
	require.NoError(t, ApplyTables(context.Background(), tables, 1024))
	require.Equal(t, versioned.statements[:1], tables.statements)
}

func TestExecutableSQL_SameObjectsForEachVersion(t *testing.T) {
	one, err := ExecutableSQL(1)
	require.NoError(t, err)
	two, err := ExecutableSQL(2)
	require.NoError(t, err)
	require.Equal(t, one, two)
}
