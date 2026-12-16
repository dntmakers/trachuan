package releasechange

import "testing"

func TestPredecessorRecipeComparison_RejectsRoundedNumbers(t *testing.T) {
	if predecessorRecipesEqual([]byte(`{"threshold":9007199254740992.0}`), []byte(`{"threshold":9007199254740993}`)) {
		t.Fatal("accepted unequal exact numbers")
	}
}
