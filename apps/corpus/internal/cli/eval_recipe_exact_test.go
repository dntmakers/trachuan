package cli

import (
	"bytes"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

func TestEvalRecipeVersion_RejectsInexactRecipe(t *testing.T) {
	raw, err := retrieval.Recipe3().JSON()
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(raw, []byte(`"lexical_weight":0.5`), []byte(`"lexical_weight":0.50000000000000001`), 1)
	if bytes.Equal(raw, bad) {
		t.Fatal("missing weight")
	}
	if _, err = evalRecipeVersion(bad); err == nil {
		t.Fatal("accepted inexact recipe")
	}
}
