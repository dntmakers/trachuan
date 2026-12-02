package build

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

type sourceFileCapture struct{ rows [][]any }

func (db *sourceFileCapture) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	db.rows = append(db.rows, append([]any(nil), args...))
	return pgconn.CommandTag{}, nil
}

func TestSourceProvenanceRecipe(t *testing.T) {
	require.Equal(t, "source-selection/2", databaseRecipe(1)["source_provenance"])
	require.NotContains(t, stepRecipe("parse").Parameters, "csa_parser")
}

func TestLoadSourceFiles_SelectedCompletenessAndRepresentation(t *testing.T) {
	v := registry.Framework{Code: "invented", Version: "1", Parser: "csa-ccm-4-1-xlsx", ParseSource: "selected.xlsx", Files: []registry.File{
		{Path: "selected.xlsx", Role: "catalog", Format: "xlsx", SHA256: parse.Default()["csa-ccm-4-1-xlsx"].SourceSHA},
		{Path: "other.xlsx", Role: "catalog", Format: "xlsx"},
		{Path: "mapping.xlsx", Role: "mapping workbook", Format: "xlsx"},
		{Path: "other.pdf", Role: "text", Format: "pdf"},
	}}
	db := &sourceFileCapture{}
	err := loadSourceFiles(context.Background(), db, databaseInputs{versions: []registry.Framework{v}}, databaseIDs{versions: map[string]int64{"invented:1": 1}})
	require.NoError(t, err)
	require.Len(t, db.rows, 4)
	for _, row := range db.rows {
		require.Len(t, row, 9)
		name := row[2].(string)
		source := "structured"
		if name == "other.pdf" {
			source = "pdf_text"
		}
		require.Equal(t, source, row[7])
		require.Equal(t, name == "selected.xlsx", row[8])
	}
}

func TestLoadSourceFiles_OnlyConsumedRoles(t *testing.T) {
	d := databaseInputs{versions: []registry.Framework{{Code: "fw-alpha", Version: "v1", Parser: "nist-oscal-800-53", LicenceKind: "synthetic", Files: []registry.File{
		{Path: "e-change-log.pdf", Role: "change log"},
		{Path: "d-text.json", Role: "text"},
		{Path: "a-guide.pdf", Role: "guide"},
		{Path: "c-mapping.xlsx", Role: "mapping workbook"},
		{Path: "b-catalog.json", Role: "catalog"},
	}}}}
	for i := range d.versions[0].Files {
		file := &d.versions[0].Files[i]
		file.SHA256 = digest([]byte(file.Path))
		file.Size = int64(len(file.Path))
	}
	db := &sourceFileCapture{}
	require.NoError(t, loadSourceFiles(context.Background(), db, d, databaseIDs{versions: map[string]int64{"fw-alpha:v1": 1}}))
	require.Len(t, db.rows, 3)
	for i, want := range []struct{ name, role string }{{"b-catalog.json", "catalog"}, {"c-mapping.xlsx", "mapping"}, {"d-text.json", "text"}} {
		require.Equal(t, i+1, db.rows[i][0])
		require.Equal(t, want.name, db.rows[i][2])
		require.Equal(t, want.role, db.rows[i][3])
	}
	require.Equal(t, "change log", d.versions[0].Files[0].Role)
}

func TestLoadSourceFiles_OCRCompleteness(t *testing.T) {
	v := registry.Framework{Code: "invented", Version: "1", Parser: "invented-pdf", ParseSource: "selected.pdf", Files: []registry.File{{Path: "selected.pdf", Role: "text", Format: "pdf", SHA256: inventedOCRTable()["invented-pdf"].SourceSHA}}}
	for _, tc := range []struct {
		gap      string
		complete bool
	}{{"", true}, {"ocr_flagged", false}, {"ocr_blocked", false}} {
		t.Run(tc.gap, func(t *testing.T) {
			var gaps []Gap
			if tc.gap != "" {
				gaps = []Gap{{Kind: tc.gap, Code: v.Code, Version: v.Version, Count: 1}}
			}
			db := &sourceFileCapture{}
			d := databaseInputs{versions: []registry.Framework{v}, parserTable: inventedOCRTable(), gaps: gaps}
			require.NoError(t, loadSourceFiles(context.Background(), db, d, databaseIDs{versions: map[string]int64{"invented:1": 1}}))
			require.Equal(t, "ocr", db.rows[0][7])
			require.Equal(t, tc.complete, db.rows[0][8])
		})
	}
}

func TestLoadSourceFiles_InventedPDFParser(t *testing.T) {
	v := registry.Framework{Code: "invented", Version: "1", Parser: "invented-pdf", ParseSource: "selected.pdf", Files: []registry.File{{Path: "selected.pdf", Role: "text", Format: "pdf", SHA256: inventedTable()["invented-pdf"].SourceSHA}, {Path: "other.pdf", Role: "text", Format: "pdf"}}}
	db := &sourceFileCapture{}
	err := loadSourceFiles(context.Background(), db, databaseInputs{versions: []registry.Framework{v}, parserTable: inventedTable()}, databaseIDs{versions: map[string]int64{"invented:1": 1}})
	require.NoError(t, err)
	require.Len(t, db.rows, 2)
	require.Equal(t, false, db.rows[0][8])
	require.Equal(t, true, db.rows[1][8])
}

func TestLoadSourceFiles_SelectedRowTakesTheCatalogTextSource(t *testing.T) {
	v := registry.Framework{Code: "invented", Version: "1", Parser: "invented-pdf", ParseSource: "selected.pdf", Files: []registry.File{{Path: "selected.pdf", Role: "text", Format: "pdf", SHA256: inventedOCRTable()["invented-pdf"].SourceSHA}, {Path: "other.pdf", Role: "text", Format: "pdf"}}}
	for _, source := range []string{"ocr", "ocr_agent_corrected"} {
		t.Run(source, func(t *testing.T) {
			db := &sourceFileCapture{}
			d := databaseInputs{versions: []registry.Framework{v}, parserTable: inventedOCRTable(), textSources: map[string]string{"invented:1": source}}
			require.NoError(t, loadSourceFiles(context.Background(), db, d, databaseIDs{versions: map[string]int64{"invented:1": 1}}))
			require.Len(t, db.rows, 2)
			require.Equal(t, "other.pdf", db.rows[0][2])
			require.Equal(t, "pdf_text", db.rows[0][7])
			require.Equal(t, "selected.pdf", db.rows[1][2])
			require.Equal(t, source, db.rows[1][7])
		})
	}
}

func TestDatabaseInputs_SchemaVersionFollowsCorrectedProvenance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sources map[string]string
		want    int
	}{
		{"no catalog provenance", nil, 1},
		{"Vision and other sources", map[string]string{"a:1": "ocr", "b:1": "structured", "c:1": "pdf_text"}, 1},
		{"corrected reading", map[string]string{"a:1": "ocr", "b:1": "ocr_agent_corrected"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, databaseInputs{textSources: tc.sources}.schemaVersion())
		})
	}
}
