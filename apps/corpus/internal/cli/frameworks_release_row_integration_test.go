//go:build integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/builderurl"
	"github.com/jackc/pgx/v5"
)

func TestFrameworksReleaseRow_InventedReleaseIgnoresWorkshop(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := t.Context()
	conn, rel, builder, _ := frameworksRecipeDatabase(t)
	if _, err := conn.Exec(ctx, `ALTER TABLE release ADD COLUMN extra_recipe jsonb DEFAULT '{"invented":true}'`); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", builder)
	t.Setenv("CORPUS_DATABASE_URL", "postgres://invalid.invalid/workshop")
	writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
	bindFrameworkSnapshot(t, conn, work, rel)
	var out, stderr bytes.Buffer
	if code := Run(ctx, []string{"frameworks", "release-row", rel}, &out, &stderr); code != 0 {
		t.Fatalf("release-row failed: %s", stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(work, rel, "release", "release.json"))
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]json.RawMessage
	if err = json.Unmarshal(data, &row); err != nil {
		t.Fatal(err)
	}
	if len(row) != 23 || row["singleton"] != nil || row["extra_recipe"] == nil {
		t.Fatal("release columns were not preserved")
	}
	var extensions map[string]string
	if err = json.Unmarshal(row["extensions"], &extensions); err != nil || len(extensions) != 1 || extensions["vector"] == "" {
		t.Fatal("wrong extension metadata")
	}
	canonical, err := builderurl.Canonical(builder)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := frameworksReleaseRowConfig(canonical, rel)
	if err != nil {
		t.Fatal(err)
	}
	read, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		t.Fatal("connect read-only fixture")
	}
	defer func() { _ = read.Close(context.Background()) }()
	if _, err = read.Exec(ctx, `DELETE FROM release`); err == nil {
		t.Fatal("metadata reader wrote to database")
	}
}
