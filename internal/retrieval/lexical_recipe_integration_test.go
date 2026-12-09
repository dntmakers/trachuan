//go:build integration

package retrieval

import (
	"context"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5/pgxpool"
)

func writeLexicalRelease(t *testing.T, db *pgxpool.Pool, recipe lexical.Recipe, statsVersion int, omitted int64) {
	t.Helper()
	ctx := context.Background()
	rows, err := db.Query(ctx, `SELECT id, content || ' ' || context_prefix FROM chunk ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	var texts []string
	for rows.Next() {
		var id int64
		var text string
		if err = rows.Scan(&id, &text); err != nil {
			t.Fatal(err)
		}
		if id == omitted {
			text = ""
		}
		ids, texts = append(ids, id), append(texts, text)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	stats, err := lexical.Train(ctx, &integrationTexts{texts: texts}, recipe)
	if err != nil {
		t.Fatal(err)
	}
	nnz := make([]int, 0, len(texts))
	for i, text := range texts {
		vector, encodeErr := lexical.Document(text, stats, recipe)
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		if _, err = db.Exec(ctx, `UPDATE chunk SET sparse=$2::sparsevec WHERE id=$1`, ids[i], sparseVector(vector, recipe.Dimensions)); err != nil {
			t.Fatal(err)
		}
		nnz = append(nnz, len(vector))
	}
	summary := stats.Summary(recipe, nnz)
	summary.Version = statsVersion
	recipeJSON, err := json.Marshal(recipe)
	if err != nil {
		t.Fatal(err)
	}
	statsJSON, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE release SET lexical_recipe=$1::jsonb, lexical_stats=$2::jsonb`, string(recipeJSON), string(statsJSON)); err != nil {
		t.Fatal(err)
	}
}

func TestOpen_ServesALexicalRecipe2Release(t *testing.T) {
	db, _, f := fixture(t)
	writeLexicalRelease(t, db, lexical.Recipe2(), 2, 3)
	e, err := Open(context.Background(), db, f, fixtureOptions())
	if err != nil {
		t.Fatal(err)
	}
	if e.Release().LexicalRecipe != lexical.Recipe2() || e.Release().LexicalStats.Version != 2 {
		t.Fatalf("opened lexical recipe %+v statistics version %d", e.Release().LexicalRecipe, e.Release().LexicalStats.Version)
	}
	if arms := collectFixture(t, e, Request{Query: "ngân hàng", Mode: "exact"}, Depths{4, 4}); len(arms.Primary.Lexical) == 0 {
		t.Fatal("retained text has no lexical candidates")
	}
	if arms := collectFixture(t, e, Request{Query: "tín dụng", Mode: "exact"}, Depths{4, 4}); len(arms.Primary.Lexical) != 0 {
		t.Fatalf("omitted table text has lexical candidates: %+v", arms.Primary.Lexical)
	}
	response, err := e.Search(context.Background(), Request{Query: "ngân hàng", Mode: "exact"})
	if err != nil || len(response.Hits) == 0 {
		t.Fatalf("search: %d hits, %v", len(response.Hits), err)
	}
}

func TestOpen_RefusesInexactLexicalRecipeRows(t *testing.T) {
	db, _, f := fixture(t)
	ctx := context.Background()
	var original string
	if err := db.QueryRow(ctx, `SELECT lexical_recipe::text FROM release`).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, db, f, fixtureOptions()); err != nil {
		t.Fatalf("recipe 1 row: %v", err)
	}
	for _, tc := range []struct{ name, update string }{
		{"extra field", `UPDATE release SET lexical_recipe = lexical_recipe || '{"note":"x"}'`},
		{"uppercase key", `UPDATE release SET lexical_recipe = (lexical_recipe - 'version') || '{"Version":1}'`},
		{"version 3", `UPDATE release SET lexical_recipe = jsonb_set(lexical_recipe, '{version}', '3')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(ctx, tc.update); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := db.Exec(ctx, `UPDATE release SET lexical_recipe=$1::jsonb`, original); err != nil {
					t.Error(err)
				}
			})
			if _, err := Open(ctx, db, f, fixtureOptions()); err == nil || err.Error() != "invalid release metadata" {
				t.Fatalf("opened: %v", err)
			}
		})
	}
	t.Run("recipe 2 with version 1 statistics", func(t *testing.T) {
		writeLexicalRelease(t, db, lexical.Recipe2(), 1, 3)
		if _, err := Open(ctx, db, f, fixtureOptions()); err == nil || err.Error() != "invalid release metadata" {
			t.Fatalf("opened: %v", err)
		}
	})
}
