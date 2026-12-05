//go:build integration

package corpusdb

import (
	"context"
	"embed"
	"errors"
	"reflect"
	"testing"

	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

//go:embed testdata/release_changes/*.sql
var releaseChangeDumps embed.FS

func TestReadReleaseChanges_DumpRestoreVersions(t *testing.T) {
	for _, tc := range []struct {
		name              string
		schemaVersion     int
		projectionVersion int
	}{
		{name: "schema_9_projection_2", schemaVersion: 9, projectionVersion: 2},
		{name: "schema_10_projection_2", schemaVersion: 10, projectionVersion: 2},
		{name: "schema_10_projection_3", schemaVersion: 10, projectionVersion: 3},
		{name: "schema_11_projection_2", schemaVersion: 11, projectionVersion: 2},
		{name: "schema_11_projection_3", schemaVersion: 11, projectionVersion: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			conn, err := pgx.Connect(ctx, testpg.NewDatabase(t, "vector", "ltree"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := conn.Close(ctx); closeErr != nil {
					t.Error(closeErr)
				}
			})
			dump, err := releaseChangeDumps.ReadFile("testdata/release_changes/" + tc.name + ".sql")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = conn.Exec(ctx, string(dump)); err != nil {
				t.Fatal(err)
			}
			var rows []releasechanges.Row
			got, err := ReadReleaseChanges(ctx, conn, ReleaseChangeLimits(), func(row releasechanges.Row) error {
				rows = append(rows, row)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			want := ProjectionResult{
				Header: releasechanges.Header{Version: tc.projectionVersion, Country: "vn", Release: "r"},
				Digest: map[int]string{2: "5cd56a066d47b1dabf20229f2343fdd242e6a1102374f3303238bdb5d27fae2a", 3: "cccdccb6aae8e284eab815fc4be12c139cccee8c1a70912cec6e2c84721471cf"}[tc.projectionVersion],
				Counts: map[string]int{"document_added": 1, "document_removed": 0, "document_validity": 0, "provision_text": 0, "document_key": 0},
			}
			if tc.projectionVersion == 3 {
				want.Counts["document_added"] = 0
				want.Counts["provision_validity"] = 1
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("projection = %+v, want %+v", got, want)
			}
			wantRows := []releasechanges.Row{{Ordinal: 1, Kind: "document_added", Payload: `{}`}}
			if tc.projectionVersion == 3 {
				wantRows = []releasechanges.Row{{Ordinal: 1, Kind: "provision_validity", Payload: `{}`}}
			}
			if !reflect.DeepEqual(rows, wantRows) {
				t.Fatalf("rows = %+v, want %+v", rows, wantRows)
			}
		})
	}
}

func TestReadReleaseChanges_RejectsWrongCountColumnShape(t *testing.T) {
	for _, name := range []string{
		"schema_10_projection_2_extra_zero",
		"schema_10_projection_2_extra_nonzero",
		"schema_10_projection_3_missing",
		"schema_10_projection_2_extra_after_digest",
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			conn, err := pgx.Connect(ctx, testpg.NewDatabase(t, "vector", "ltree"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := conn.Close(ctx); closeErr != nil {
					t.Error(closeErr)
				}
			})
			dump, err := releaseChangeDumps.ReadFile("testdata/release_changes/" + name + ".sql")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = conn.Exec(ctx, string(dump)); err != nil {
				t.Fatal(err)
			}
			_, err = ReadReleaseChanges(ctx, conn, ReleaseChangeLimits(), nil)
			var invalid *InvalidProjectionError
			if !errors.As(err, &invalid) {
				t.Fatalf("expected invalid projection shape error, got %v", err)
			}
		})
	}
}
