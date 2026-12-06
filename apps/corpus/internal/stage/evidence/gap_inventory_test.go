package evidence

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestProcessRefusesUnsupportedGapPolicy(t *testing.T) {
	run := stage.Run{Country: "vn", Rel: "20990101_1", Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}}}
	_, err := New(Config{}).Process(context.Background(), stage.Env{}, run, stage.Item{Key: "wrong"})
	if err == nil || !strings.Contains(err.Error(), "gap policy verification not supported yet") {
		t.Fatalf("expected gap policy refusal, got %v", err)
	}
}

func TestEvalInventoryBinding(t *testing.T) {
	store := artifact.Store{Root: realTempDir(t)}
	hash := strings.Repeat("a", 64)
	art, err := store.Publish(context.Background(), "eval", hash, hash, func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "gap-inventory.json"), []byte(`[["fetch","vn:a","not_found",""]]`), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	inv := inventory{Gaps: []gapRow{{Stage: "fetch", ItemKey: "vn:a", Kind: "not_found"}}}
	if _, err = verifyEvalGapInventory(store.Abs(art.Path), art.SHA256, inv); err != nil {
		t.Fatal(err)
	}
	inv.Gaps[0].ItemKey = "vn:b"
	if _, err = verifyEvalGapInventory(store.Abs(art.Path), art.SHA256, inv); err == nil {
		t.Fatal("changed inventory accepted")
	}
	missing, err := store.Publish(context.Background(), "eval", hash, strings.Repeat("b", 64), func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "report.json"), []byte("{}"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = verifyEvalGapInventory(store.Abs(missing.Path), missing.SHA256, inv); err == nil {
		t.Fatal("missing inventory accepted")
	}
	if _, err = verifyEvalGapInventory(store.Abs(art.Path), strings.Repeat("0", 64), inv); err == nil {
		t.Fatal("rebound manifest accepted")
	}
}
