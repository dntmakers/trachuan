package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOpenDraft_LexicalRecipeAndStatisticsVersions(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://localhost/unused")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	hash := strings.Repeat("a", 64)
	recipe1, recipe2 := lexical.Recipe1(), lexical.Recipe2()
	recipe3 := recipe2
	recipe3.Version = 3
	mixed := recipe1
	mixed.Input = recipe2.Input
	reached := errors.New("metadata accepted")
	for _, tc := range []struct {
		name   string
		recipe lexical.Recipe
		stats  int
		valid  bool
	}{
		{"recipe 1", recipe1, 1, true},
		{"recipe 2", recipe2, 2, true},
		{"recipe 2 with version 1 statistics", recipe2, 1, false},
		{"recipe 1 with version 2 statistics", recipe1, 2, false},
		{"recipe 3", recipe3, 3, false},
		{"recipe 1 version with the recipe 2 input", mixed, 1, false},
		{"zero recipe", lexical.Recipe{}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := Release{Country: "vn", Rel: "20990101", SchemaVersion: corpusdb.SchemaVersion, RetrievalRecipe: Recipe4(), LexicalRecipe: tc.recipe, ChunkRecipe: json.RawMessage(`{}`), EvaluationSummary: json.RawMessage(`{}`), SourceManifestHash: hash, BuildInputHash: hash, BuildRecipeHash: hash, BuiltAt: time.Now(), LexicalStats: lexical.StatsSummary{Version: tc.stats, AvgDL: 1, VocabularySHA256: hash, DFSHA256: hash}}
			_, err := OpenDraft(context.Background(), pool, failingRecipeEmbedder{reached}, release, Options{Now: time.Now, Profile: "serving"})
			if tc.valid {
				if !errors.Is(err, reached) {
					t.Fatalf("refused: %v", err)
				}
			} else if err == nil || err.Error() != "invalid release metadata" {
				t.Fatalf("accepted: %v", err)
			}
		})
	}
}
