//go:build integration

package serve

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestOpen_RefusesDDLThatDisagreesWithTheReleaseRow(t *testing.T) {
	ctx := context.Background()
	t.Run("schema 2 from build", func(t *testing.T) {
		e, _ := buildFixture(t, false)
		var version int
		require.NoError(t, e.db.QueryRow(ctx, `SELECT schema_version FROM release`).Scan(&version))
		require.Equal(t, 2, version)
		status, err := e.CorpusStatus(ctx, StatusRequest{}, fakeCaller("*"))
		require.NoError(t, err)
		require.Equal(t, "structured", status.Versions["fw:fw-gamma:1"].Sources[0].TextSource)
		_, err = e.db.Exec(ctx, `UPDATE source_file SET text_source='ocr_agent_corrected' WHERE version_id=(SELECT id FROM framework_version WHERE framework_code='fw-gamma')`)
		require.NoError(t, err)
		for _, tc := range []struct{ name, change, undo string }{
			{"schema 2 tables labeled 1", `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=1;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 1)`,
				`ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=2;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2)`},
			{"schema 2 missing evidence provenance", `ALTER TABLE mapping_evidence DROP COLUMN text_source`,
				`ALTER TABLE mapping_evidence ADD COLUMN text_source text CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected'))`},
			{"schema 2 unvalidated evidence provenance", `ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_text_source_check;
 ALTER TABLE mapping_evidence ADD CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected')) NOT VALID`,
				`ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_text_source_check;
 ALTER TABLE mapping_evidence ADD CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected'))`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, execErr := e.db.Exec(ctx, tc.change)
				require.NoError(t, execErr)
				_, openErr := Open(ctx, e.db, syntheticQuery{}, Options{CursorKey: e.key})
				require.ErrorIs(t, openErr, ErrUnavailable)
				_, execErr = e.db.Exec(ctx, tc.undo)
				require.NoError(t, execErr)
				_, openErr = Open(ctx, e.db, syntheticQuery{}, Options{CursorKey: e.key})
				require.NoError(t, openErr)
			})
		}
		_, err = e.db.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=3`)
		require.NoError(t, err)
		_, err = Open(ctx, e.db, syntheticQuery{}, Options{CursorKey: e.key})
		require.ErrorIs(t, err, ErrUnavailable)
	})

	t.Run("schema 1 direct DDL", func(t *testing.T) {
		e, _ := buildSchemaOneFixture(t, false)
		var version int
		require.NoError(t, e.db.QueryRow(ctx, `SELECT schema_version FROM release`).Scan(&version))
		require.Equal(t, 1, version)
		status, err := e.CorpusStatus(ctx, StatusRequest{}, fakeCaller("*"))
		require.NoError(t, err)
		require.Equal(t, "structured", status.Versions["fw:fw-gamma:1"].Sources[0].TextSource)
		corrected := `UPDATE source_file SET text_source='ocr_agent_corrected' WHERE version_id=(SELECT id FROM framework_version WHERE framework_code='fw-gamma')`
		_, err = e.db.Exec(ctx, corrected)
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, "source_file_text_source_check", pgErr.ConstraintName)
		for _, tc := range []struct{ name, change, undo string }{
			{"schema 1 holding the corrected value", `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;` + corrected + `;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr')) NOT VALID`,
				`ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check; UPDATE source_file SET text_source='structured';
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr'))`},
			{"schema 1 tables labeled 2", `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=2;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2)`,
				`ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=1;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 1)`},
			{"schema 1 label with evidence provenance", `ALTER TABLE mapping_evidence ADD COLUMN text_source text`, `ALTER TABLE mapping_evidence DROP COLUMN text_source`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, execErr := e.db.Exec(ctx, tc.change)
				require.NoError(t, execErr)
				_, openErr := Open(ctx, e.db, syntheticQuery{}, Options{CursorKey: e.key})
				require.ErrorIs(t, openErr, ErrUnavailable)
				_, execErr = e.db.Exec(ctx, tc.undo)
				require.NoError(t, execErr)
				_, openErr = Open(ctx, e.db, syntheticQuery{}, Options{CursorKey: e.key})
				require.NoError(t, openErr)
			})
		}
		_, err = e.db.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=3`)
		require.NoError(t, err)
		_, err = Open(ctx, e.db, syntheticQuery{}, Options{CursorKey: e.key})
		require.ErrorIs(t, err, ErrUnavailable)
	})
}
