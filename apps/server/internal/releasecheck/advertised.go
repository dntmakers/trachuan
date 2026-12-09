package releasecheck

import (
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type advertisedRecipes struct {
	response  string
	lexical   []lexical.Recipe
	retrieval []retrieval.Recipe
}

func legacyResponse() advertisedRecipes {
	return advertisedRecipes{"the legacy response", []lexical.Recipe{legacyLexicalRecipe()}, legacyRetrievalRecipes()}
}

func supportedResponse() advertisedRecipes {
	return advertisedRecipes{"the version-2 response", lexical.SupportedRecipes(), retrieval.SupportedRecipes()}
}

func (a advertisedRecipes) admit(r retrieval.Release) error {
	if !slices.Contains(a.lexical, r.LexicalRecipe) {
		return fmt.Errorf("target lexical recipe is not in %s", a.response)
	}
	policy := r.RetrievalRecipe
	policy.Abstention.Threshold, policy.Abstention.CalibrationSHA256 = nil, ""
	if !slices.Contains(a.retrieval, policy) {
		return fmt.Errorf("target retrieval policy is not in %s", a.response)
	}
	return nil
}
