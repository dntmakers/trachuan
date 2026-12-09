//go:build integration

package retrieval

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func writeRetrievalRecipe(t *testing.T, db *pgxpool.Pool, e *Engine, recipe Recipe) {
	t.Helper()
	recipe.Abstention.Threshold, recipe.Abstention.CalibrationSHA256 = e.release.RetrievalRecipe.Abstention.Threshold, e.release.RetrievalRecipe.Abstention.CalibrationSHA256
	raw, err := json.Marshal(recipe)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(context.Background(), `UPDATE release SET retrieval_recipe=$1::jsonb`, string(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestOpen_ServesARecipe5Release(t *testing.T) {
	db, e, f := fixture(t)
	writeRetrievalRecipe(t, db, e, Recipe5())
	ctx := context.Background()
	served, err := Open(ctx, db, f, fixtureOptions())
	if err != nil {
		t.Fatal(err)
	}
	if got := served.Release().RetrievalRecipe; got.Version != 5 || got.Routing != "vn-number/2" || !got.Supported() {
		t.Fatalf("opened retrieval recipe %+v", got)
	}
	p, err := served.Prepare(ctx, Request{Query: "ngan hang", Mode: "exact"})
	if err != nil || p.EffectiveQuery != "ngân hàng" || !p.QueryChanged {
		t.Fatalf("recipe 5 restoration: %+v %v", p, err)
	}
	response, err := served.Search(ctx, Request{Query: "ngân hàng", Mode: "exact"})
	if err != nil || len(response.Hits) == 0 {
		t.Fatalf("search: %d hits, %v", len(response.Hits), err)
	}
}

func TestOpen_RefusesInexactRetrievalRecipeRows(t *testing.T) {
	db, e, f := fixture(t)
	ctx := context.Background()
	var original string
	if err := db.QueryRow(ctx, `SELECT retrieval_recipe::text FROM release`).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, db, f, fixtureOptions()); err != nil {
		t.Fatalf("recipe 2 row: %v", err)
	}
	for _, tc := range []struct{ name, update string }{
		{"extra field", `UPDATE release SET retrieval_recipe = retrieval_recipe || '{"note":"x"}'`},
		{"extra nested field", `UPDATE release SET retrieval_recipe = jsonb_set(retrieval_recipe, '{ann,note}', '"x"')`},
		{"uppercase key", `UPDATE release SET retrieval_recipe = (retrieval_recipe - 'version') || '{"Version":2}'`},
		{"null routing", `UPDATE release SET retrieval_recipe = jsonb_set(retrieval_recipe, '{routing}', 'null')`},
		{"routing 2 on recipe 2", `UPDATE release SET retrieval_recipe = jsonb_set(retrieval_recipe, '{routing}', '"vn-number/2"')`},
		{"version 5 with routing 1", `UPDATE release SET retrieval_recipe = jsonb_set(retrieval_recipe, '{version}', '5')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(ctx, tc.update); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := db.Exec(ctx, `UPDATE release SET retrieval_recipe=$1::jsonb`, original); err != nil {
					t.Error(err)
				}
			})
			if _, err := Open(ctx, db, f, fixtureOptions()); err == nil || err.Error() != "invalid release metadata" {
				t.Fatalf("opened: %v", err)
			}
		})
	}
	writeRetrievalRecipe(t, db, e, Recipe4())
	if _, err := db.Exec(ctx, `UPDATE release SET retrieval_recipe = jsonb_set(retrieval_recipe, '{routing}', '"vn-number/2"')`); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, db, f, fixtureOptions()); err == nil || err.Error() != "invalid release metadata" {
		t.Fatalf("opened recipe 4 with routing 2: %v", err)
	}
}

func TestRead_NumberLookupFollowsTheReleaseNumberRule(t *testing.T) {
	db, e := readFixture(t)
	readExec(t, db, `UPDATE document SET number='50/2024/TT NHNN', number_norm='50/2024/TT NHNN' WHERE id=3`)
	spaced := "50 / 2024 / TT  NHNN"
	if r := readItems(t, e, ReadItem{Number: spaced}).Items[0]; r.Error != "not_found" {
		t.Fatalf("recipe 2 matched with the document-number/3 rule: %+v", r)
	}
	for _, recipe := range []Recipe{Recipe5(), Recipe2()} {
		e.release.RetrievalRecipe = recipe
		byNumber := readItems(t, e, ReadItem{Number: "50/2024/TT NHNN"}).Items[0]
		byHandle := readItems(t, e, ReadItem{Handle: "vn:3"}).Items[0]
		if byNumber.Error != "" || !reflect.DeepEqual(byNumber, byHandle) {
			t.Fatalf("recipe %d exact number: %+v", recipe.Version, byNumber)
		}
	}
	e.release.RetrievalRecipe = Recipe5()
	byHandle := readItems(t, e, ReadItem{Handle: "vn:3"}).Items[0]
	if r := readItems(t, e, ReadItem{Number: spaced}).Items[0]; r.Error != "" || !reflect.DeepEqual(r, byHandle) {
		t.Fatalf("recipe 5 did not apply the document-number/3 rule: %+v", r)
	}
}
