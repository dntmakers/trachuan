package extract

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/pgfake"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestProcessFixture_Ping(t *testing.T) {
	if err := processFixtureDB(t, artifact.Result{}).Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func processFixtureDB(t *testing.T, fetch artifact.Result) *pgxpool.Pool {
	return processFixtureDBWithRow(t, fetch, nil)
}

func processFixtureDBWithRow(t *testing.T, fetch artifact.Result, row *store.GetRunOCRSelectionRow) *pgxpool.Pool {
	t.Helper()
	return pgfake.New(t, func(backend *pgproto3.Backend, query string) error {
		switch {
		case strings.HasPrefix(query, "-- name: GetExtractInput :one"):
			backend.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{
				{Name: []byte("path"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("sha256"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
			}})
			backend.Send(&pgproto3.DataRow{Values: [][]byte{[]byte(fetch.Path), []byte(fetch.SHA256)}})
			backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
		case strings.HasPrefix(query, "-- name: ListComponentFetchInventory :many"):
			backend.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{
				{Name: []byte("item_key"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("state"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("artifact_id"), DataTypeOID: pgtype.Int8OID, DataTypeSize: 8, TypeModifier: -1},
				{Name: []byte("item_input_hash"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("item_recipe_hash"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("artifact_stage"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("artifact_item_key"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("artifact_input_hash"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("artifact_recipe_hash"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("path"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("sha256"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
			}})
			if fetch.SHA256 != "" {
				inputHash := fetch.InputHash
				if inputHash == "" {
					inputHash = strings.Repeat("a", 64)
				}
				recipe := strings.Repeat("b", 64)
				backend.Send(&pgproto3.DataRow{Values: [][]byte{[]byte("vn:vbpl:1"), []byte("done"), []byte("1"), []byte(inputHash), []byte(recipe), []byte("fetch"), []byte("vn:vbpl:1"), []byte(inputHash), []byte(recipe), []byte(fetch.Path), []byte(fetch.SHA256)}})
			}
			backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
		case strings.HasPrefix(query, "-- name: ListExtractInputs :many"):
			backend.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{
				{Name: []byte("item_key"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
				{Name: []byte("sha256"), DataTypeOID: pgtype.TextOID, DataTypeSize: -1, TypeModifier: -1},
			}})
			if fetch.SHA256 != "" {
				backend.Send(&pgproto3.DataRow{Values: [][]byte{[]byte("vn:vbpl:1"), []byte(fetch.SHA256)}})
			}
			backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
		case strings.HasPrefix(query, "-- name: GetRunOCRSelection :one"):
			if row == nil {
				backend.Send(&pgproto3.RowDescription{})
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 0")})
			} else {
				sendFixtureSelection(backend, *row)
			}
		default:
			return fmt.Errorf("unexpected query")
		}
		return nil
	})
}

func sendFixtureSelection(backend *pgproto3.Backend, row store.GetRunOCRSelectionRow) {
	value := func(v any) []byte {
		switch x := v.(type) {
		case *string:
			if x == nil {
				return nil
			}
			return []byte(*x)
		case *int64:
			if x == nil {
				return nil
			}
			return []byte(fmt.Sprint(*x))
		case pgtype.Int4:
			if !x.Valid {
				return nil
			}
			return []byte(fmt.Sprint(x.Int32))
		case []byte:
			return x
		default:
			return []byte(fmt.Sprint(v))
		}
	}
	values := []any{row.RunID, row.ItemKey, row.Gap, row.PdfSha256, row.OcrTextID, row.OcrCheckID, row.SelectionVersion, row.SelectionState, row.TextSource, row.FetchSha256, row.TextPdfSha256, row.CheckOcrTextID, row.EngineID, row.TextSha256, row.CheckerID, row.ResultSha256, row.Flagged, row.CheckResult}
	oids := []uint32{pgtype.Int8OID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.Int8OID, pgtype.Int8OID, pgtype.Int4OID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.Int8OID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.Int4OID, pgtype.JSONBOID}
	fields := make([]pgproto3.FieldDescription, len(values))
	data := make([][]byte, len(values))
	for i, v := range values {
		fields[i] = pgproto3.FieldDescription{Name: []byte(fmt.Sprintf("col%d", i)), DataTypeOID: oids[i], DataTypeSize: -1, TypeModifier: -1}
		data[i] = value(v)
	}
	backend.Send(&pgproto3.RowDescription{Fields: fields})
	backend.Send(&pgproto3.DataRow{Values: data})
	backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
}
