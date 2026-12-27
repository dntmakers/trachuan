//go:build integration

package serve

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"

	"github.com/stretchr/testify/require"
)

func TestOpen_RefusesDDLThatDisagreesWithTheReleaseRow(t *testing.T) {
	ctx := context.Background()
	e, _ := buildFixture(t, false)
	var version int
	require.NoError(t, e.db.QueryRow(ctx, `SELECT schema_version FROM release`).Scan(&version))
	require.Equal(t, 3, version)
	status, err := e.CorpusStatus(ctx, StatusRequest{}, fakeCaller("*"))
	require.NoError(t, err)
	require.Equal(t, "structured", status.Versions["fw:fw-gamma:1"].Sources[0].TextSource)
	_, err = e.db.Exec(ctx, `UPDATE source_file SET text_source='ocr_agent_corrected' WHERE version_id=(SELECT id FROM framework_version WHERE framework_code='fw-gamma')`)
	require.NoError(t, err)
	for _, tc := range []struct{ name, change, undo string }{
		{"schema 1 release row", `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=1;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 1)`,
			`ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=3;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 3)`},
		{"missing body blocks", `ALTER TABLE control_text RENAME COLUMN body_blocks TO blocks`, `ALTER TABLE control_text RENAME COLUMN blocks TO body_blocks`},
		{"missing evidence provenance", `ALTER TABLE mapping_evidence DROP COLUMN text_source`,
			`ALTER TABLE mapping_evidence ADD COLUMN text_source text CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected'))`},
		{"unvalidated evidence provenance", `ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_text_source_check;
 ALTER TABLE mapping_evidence ADD CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected')) NOT VALID`,
			`ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_text_source_check;
 ALTER TABLE mapping_evidence ADD CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected'))`},
		{"drifted source_file provenance", `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr')) NOT VALID`,
			`ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected'))`},
		{"unvalidated source_file provenance", `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected')) NOT VALID`,
			`ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected'))`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, execErr := e.db.Exec(ctx, tc.change)
			require.NoError(t, execErr)
			_, openErr := Open(ctx, e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
			require.ErrorIs(t, openErr, ErrUnavailable)
			_, execErr = e.db.Exec(ctx, tc.undo)
			require.NoError(t, execErr)
			_, openErr = Open(ctx, e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
			require.NoError(t, openErr)
		})
	}
	_, err = e.db.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=2`)
	require.NoError(t, err)
	_, err = Open(ctx, e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestOpen_RefusesSchemaThreeTablesLabeledTwo(t *testing.T) {
	ctx := context.Background()
	e, _ := buildFixture(t, false)
	_, err := e.db.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=2;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2);
 UPDATE release SET parse_recipe=jsonb_set(jsonb_set(parse_recipe,'{version}','7'),'{parameters,schema}','"controls/1"')`)
	require.NoError(t, err)
	_, err = Open(ctx, e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
	require.ErrorIs(t, err, ErrUnavailable)
	require.NoError(t, rowfixture.UseSchema(ctx, e.db, 2))
	_, err = Open(ctx, e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
	require.NoError(t, err)
}

func TestOpen_ServesAReleaseMadeBeforeTextBlocks(t *testing.T) {
	ctx := context.Background()
	e, trace := buildFixture(t, false)
	request := Request{Query: "Invented quartz second safeguard", Limit: 5}
	want, err := e.Search(ctx, request, fakeCaller("*"))
	require.NoError(t, err)
	require.NotEmpty(t, want.Hits)
	require.NoError(t, rowfixture.UseSchema(ctx, e.db, 2))
	_, err = e.db.Exec(ctx, `UPDATE release SET parse_recipe=jsonb_set(jsonb_set(parse_recipe,'{version}','7'),'{parameters,schema}','"controls/1"')`)
	require.NoError(t, err)
	trace.reset()
	old, err := Open(context.WithValue(ctx, openingTraceKey{}, true), e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
	require.NoError(t, err)
	trace.assertProjection(t, nil)
	got, err := old.Search(ctx, request, fakeCaller("*"))
	require.NoError(t, err)
	require.Equal(t, want, got)
}
