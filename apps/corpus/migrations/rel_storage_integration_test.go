//go:build integration

package migrations_test

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/apps/corpus/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestRelStorageMigration_Compatibility(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(testdb.NewEmpty(t))
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"20990101", "20990101_01"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn',$1,'failed','{}')`, rel); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := provider.UpTo(ctx, 19); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM run WHERE rel_storage_contract = 'legacy/1'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("legacy rows: count=%d error=%v", count, err)
	}
	cases := []struct {
		rel, country, mode string
		valid              bool
	}{
		{"20990101_100", "vn", "law-rel-storage/1", true},
		{"20000229_1", "vn", "law-rel-storage/1", true},
		{"20990101_" + strings.Repeat("9", 44), "vn", "law-rel-storage/1", true},
		{"20990101_" + strings.Repeat("9", 45), "vn", "law-rel-storage/1", false},
		{"20990229_1", "vn", "law-rel-storage/1", false},
		{"19000229_1", "vn", "law-rel-storage/1", false},
		{"00000101_1", "vn", "law-rel-storage/1", false},
		{"20991301_1", "vn", "law-rel-storage/1", false},
		{"20990100_1", "vn", "law-rel-storage/1", false},
		{"20990101_01", "us", "law-rel-storage/1", false},
		{"20990101", "us", "law-rel-storage/1", false},
		{"20990101_1", "VN", "law-rel-storage/1", false},
		{"20990101_1", "us", "unknown", false},
		{"20990101_100", "us", "legacy/1", false},
	}
	for _, tc := range cases {
		t.Run(tc.country+"/"+tc.rel+"/"+tc.mode, func(t *testing.T) {
			_, err := db.ExecContext(ctx, `INSERT INTO run(country,rel,state,snapshot,rel_storage_contract) VALUES ($1,$2,'failed','{}',$3)`, tc.country, tc.rel, tc.mode)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990102_1','failed','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE run SET rel_storage_contract = 'law-rel-storage/1' WHERE rel = '20990102_1'`); err == nil {
		t.Fatal("legacy to wide mode change succeeded")
	}
	if _, err := db.ExecContext(ctx, `UPDATE run SET rel_storage_contract = 'legacy/1' WHERE rel = '20000229_1'`); err == nil {
		t.Fatal("wide to legacy mode change succeeded")
	}
	if _, err := provider.Down(ctx); err == nil {
		t.Fatal("downgrade accepted wide rows")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM run WHERE rel_storage_contract = 'law-rel-storage/1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("downgrade legacy rows: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM run WHERE rel IN ('20990101','20990101_01')`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("downgraded legacy rows: count=%d error=%v", count, err)
	}
}
