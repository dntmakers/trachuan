//go:build integration

package evidence

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLoadMembers_UsesFrozenInventoryAndBuildHash(t *testing.T) {
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var id int64
	if err = db.QueryRow(ctx, `INSERT INTO run (country,rel,state,snapshot) VALUES ('vn','20990101','running','{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	run := stage.Run{ID: id, Country: "vn", Rel: "20990101", Snapshot: stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":1}}`)}}
	q := store.New(db)
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}, {DocumentKey: "vn:vbpl:2", Source: "vbpl", SourceID: "2", Class: "primary", Disposition: "withdrawn"}}
	if err = membership.PublishPhase(ctx, q, id, membership.Final, entries); err != nil {
		t.Fatal(err)
	}
	inv, err := build.LoadInventory(ctx, q, run, "relate")
	if err != nil {
		t.Fatal(err)
	}
	dir := realTempDir(t)
	writeHash := func(hash string) {
		t.Helper()
		if writeErr := os.WriteFile(filepath.Join(dir, "build.json"), []byte(buildRecipeFixture(t, fmt.Sprintf(`{"identity_inventory_hash":%q}`, hash))), 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	writeHash(inv.IdentityHash())
	s := New(Config{})
	env := stage.Env{DB: db}
	got, err := s.loadMembers(ctx, env, run, dir)
	if err != nil || !got.IsActive("vn:vbpl:1") || got.Disposition("vn:vbpl:2") != "withdrawn" {
		t.Fatalf("members=%+v err=%v", got, err)
	}
	writeHash(strings.Repeat("0", 64))
	if _, err = s.loadMembers(ctx, env, run, dir); err == nil || !strings.Contains(err.Error(), "differs from the build") {
		t.Fatalf("mismatched hash: %v", err)
	}
}
