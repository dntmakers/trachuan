package retrieval

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func TestDecodeLawRecipeSet(t *testing.T) {
	doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	dense, err := json.Marshal(DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	lex, err := lexical.Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	ranking, err := Recipe3().JSON()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeLawRecipeSet(dense, []byte(`{"version":2}`), lex, ranking); err != nil {
		t.Fatal(err)
	}
	fields := [][]byte{dense, []byte(`{"version":2}`), lex, ranking}
	for i := range fields {
		for _, raw := range [][]byte{nil, []byte(`null`)} {
			candidate := append([][]byte(nil), fields...)
			candidate[i] = raw
			if _, err = DecodeLawRecipeSet(candidate[0], candidate[1], candidate[2], candidate[3]); err == nil {
				t.Errorf("accepted absent required recipe %d", i)
			}
		}
	}
	for _, raw := range [][]byte{[]byte(`null`), []byte(`{"k":1,"K":2}`)} {
		if _, err = DecodeLawRecipeSet(dense, raw, lex, ranking); err == nil {
			t.Fatal("accepted invalid chunk recipe")
		}
	}
}
