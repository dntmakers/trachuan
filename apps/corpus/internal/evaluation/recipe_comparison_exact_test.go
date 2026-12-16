package evaluation

import (
	"bytes"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

func TestSameMRRRecipes_UsesExactDecimalEquality(t *testing.T) {
	r := retrieval.Recipe3()
	r.Abstention.Threshold = new(.75)
	previous := withComparisonRecipe(t, toleranceReport(t, .7247), r)
	current := withComparisonRecipe(t, toleranceReport(t, .7226), r)
	current.RetrievalRecipe = bytes.Replace(current.RetrievalRecipe, []byte(`"threshold":0.75`), []byte(`"threshold":0.75000000000000001`), 1)
	if bytes.Equal(current.RetrievalRecipe, previous.RetrievalRecipe) {
		t.Fatal("missing threshold")
	}
	if sameMRRRecipes(&current, &previous) {
		t.Fatal("accepted unequal decimals")
	}
}
