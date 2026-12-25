package evidence

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func buildRecipeFixture(t *testing.T, raw string) string {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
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
	fields["dense_recipe"], fields["chunk_recipe"], fields["lexical_recipe"], fields["retrieval_recipe"] = dense, json.RawMessage(`{"version":2}`), lex, ranking
	result, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(result)
}
