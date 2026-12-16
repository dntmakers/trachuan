package build

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"

	"github.com/jackc/pgx/v5"
)

type recipeRow struct{ recipes [4]json.RawMessage }

func (r recipeRow) Scan(dest ...any) error {
	*dest[0].(*bool) = true
	for i := 1; i < len(dest); i++ {
		*dest[i].(*[]byte) = r.recipes[i-1]
	}
	return nil
}

type recipeQuery struct{ row recipeRow }

func (q recipeQuery) QueryRow(context.Context, string, ...any) pgx.Row { return q.row }

func TestReadReleaseRecipes_QueryErrorIsNotInvalidContents(t *testing.T) {
	want := errors.New("connection failed")
	q := detectorQuery(func(context.Context, string, ...any) pgx.Row {
		return detectorRow(func(...any) error { return want })
	})
	_, _, err := readReleaseRecipes(context.Background(), q, BuildRecord{}, false)
	if !errors.Is(err, want) || incompleteDatabase(err) {
		t.Fatalf("query error misclassified: %v", err)
	}
}

func TestReadReleaseRecipes_ClassifiesInvalidContents(t *testing.T) {
	q := recipeQuery{recipeRow{[4]json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{}`), json.RawMessage(`{}`), json.RawMessage(`{}`)}}}
	_, _, err := readReleaseRecipes(context.Background(), q, BuildRecord{}, false)
	if !incompleteDatabase(err) {
		t.Fatalf("invalid stored recipe did not classify as incomplete database: %v", err)
	}
}

func TestMatchReleaseRecord_RecipeNumbers(t *testing.T) {
	doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	dense, err := json.Marshal(retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	lex, err := lexical.Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	ranking, err := retrieval.Recipe3().JSON()
	if err != nil {
		t.Fatal(err)
	}
	bad := json.RawMessage(`{"value":1.` + strings.Repeat("0", 400) + `}`)
	valid := json.RawMessage(`{"value":1}`)
	equivalent := json.RawMessage(`{"value":1.0}`)
	different := json.RawMessage(`{"value":1.00000000000000001}`)
	for _, tc := range []struct {
		name             string
		stored, expected json.RawMessage
		want             bool
	}{
		{"equivalent", valid, equivalent, true},
		{"different", valid, different, false},
		{"null stored", json.RawMessage(`null`), valid, false},
		{"null expected", valid, json.RawMessage(`null`), false},
		{"case alias in stored", json.RawMessage(`{"k":1,"K":2}`), valid, false},
		{"case alias both", json.RawMessage(`{"k":1,"K":2}`), json.RawMessage(`{"k":1,"K":2}`), false},
		{"inadmissible both", bad, bad, false},
		{"inadmissible stored", bad, valid, false},
		{"inadmissible expected", valid, bad, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := BuildRecord{DenseRecipe: dense, ChunkRecipe: tc.expected, LexicalRecipe: lex, RetrievalRecipe: ranking}
			q := recipeQuery{recipeRow{[4]json.RawMessage{dense, tc.stored, lex, ranking}}}
			matched, err := matchReleaseRecord(context.Background(), q, record, true)
			if matched != tc.want || (tc.want && err != nil) {
				t.Fatalf("matched=%t err=%v want=%t", matched, err, tc.want)
			}
		})
	}
}
