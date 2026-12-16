package build

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
)

func TestVerifyDetectorDatabase_RejectsMatchingAliasedChunk(t *testing.T) {
	ctx := context.Background()
	input, hash := strings.Repeat("a", 64), strings.Repeat("b", 64)
	run := stage.Run{ID: 1, Country: "vn", Rel: "20990101"}
	name, _ := DatabaseName(run.Country, run.Rel)
	doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	dense, _ := json.Marshal(retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()})
	lex, _ := lexical.Recipe1().JSON()
	retr, _ := retrieval.Recipe3().JSON()
	chunk := []byte(`{"k":1,"K":2}`)
	record := BuildRecord{Version: 1, Country: run.Country, Rel: run.Rel, DatabaseName: name, BuildInputHash: input, BuildRecipeHash: hash, Counts: map[string]int64{"document": 2}, DenseRecipe: dense, ChunkRecipe: chunk, LexicalRecipe: lex, RetrievalRecipe: retr}
	data, _ := json.Marshal(record)
	store := artifact.Store{Root: t.TempDir()}
	art, err := store.Publish(ctx, "build", input, hash, func(dir string) error { return os.WriteFile(filepath.Join(dir, "build.json"), data, 0600) })
	if err != nil {
		t.Fatal(err)
	}
	workshop := detectorQuery(func(_ context.Context, _ string, _ ...any) pgx.Row {
		return detectorRow(func(dest ...any) error {
			for i, v := range []string{art.Path, art.SHA256, input, hash, "build", "vn/20990101", input, hash} {
				*dest[i].(*string) = v
			}
			return nil
		})
	})
	release := detectorQuery(func(_ context.Context, sql string, _ ...any) pgx.Row {
		return detectorRow(func(dest ...any) error {
			switch {
			case strings.Contains(sql, "shobj_description"):
				marker := fmt.Sprintf("vn/20990101:%s:%s", input, hash)
				*dest[0].(**string) = &marker
			case strings.Contains(sql, "FROM release"):
				*dest[0].(*bool) = true
				for i, v := range [][]byte{dense, chunk, lex, retr} {
					*dest[i+1].(*[]byte) = v
				}
			default:
				*dest[0].(*int64) = 2
			}
			return nil
		})
	})
	if _, err = VerifyDetectorDatabase(ctx, workshop, release, store, run); err == nil {
		t.Fatal("accepted case-aliased chunk")
	}
}
