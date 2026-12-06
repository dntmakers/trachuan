package eval

import (
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestGapRecipeIsDistinct(t *testing.T) {
	s := New(Config{})
	legacy := s.Recipe(stage.Snapshot{})
	optedIn := s.Recipe(stage.Snapshot{GapPolicy: &stage.GapPolicy{}})
	if optedIn == legacy {
		t.Fatal("gap inventory reused legacy recipe")
	}
}

func TestCanonicalGapInventory(t *testing.T) {
	rows := []store.Gap{
		{Stage: "fetch", ItemKey: "vn:b", Kind: "not_found", Detail: ""},
		{Stage: "build", ItemKey: "vn:a", Kind: "knowledge_stale", Detail: "claim:text"},
	}
	got, err := canonicalGapInventory(rows, "vn/20990101_1", []stage.Gap{{Kind: "eval_floor_failed", Detail: "exact:mrr"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `[["build","vn:a","knowledge_stale","claim:text"],["eval","vn/20990101_1","eval_floor_failed","exact:mrr"],["fetch","vn:b","not_found",""]]`
	if string(got) != want {
		t.Fatalf("inventory = %s, want %s", got, want)
	}
	rows = append(rows, rows[0])
	if _, err := canonicalGapInventory(rows, "vn/20990101_1", nil); err == nil {
		t.Fatal("duplicate accepted")
	}
}
