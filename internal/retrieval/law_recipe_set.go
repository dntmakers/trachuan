package retrieval

import (
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type LawRecipeSet struct {
	Dense     DenseRecipe
	Lexical   lexical.Recipe
	Retrieval Recipe
}

func DecodeLawRecipeSet(dense, chunk, lex, ranking []byte) (LawRecipeSet, error) {
	for _, field := range []struct {
		name string
		raw  []byte
	}{{"dense_recipe", dense}, {"chunk_recipe", chunk}, {"lexical_recipe", lex}, {"retrieval_recipe", ranking}} {
		if !exactjson.ValidRecipe(field.raw) {
			return LawRecipeSet{}, fmt.Errorf("invalid %s", field.name)
		}
	}
	var out LawRecipeSet
	var err error
	if out.Dense, err = DecodeDenseRecipe(dense); err != nil {
		return LawRecipeSet{}, fmt.Errorf("decode dense_recipe: %w", err)
	}
	if out.Lexical, err = lexical.Decode(lex); err != nil {
		return LawRecipeSet{}, fmt.Errorf("decode lexical_recipe: %w", err)
	}
	if out.Retrieval, err = DecodeRecipe(ranking); err != nil {
		return LawRecipeSet{}, fmt.Errorf("decode retrieval_recipe: %w", err)
	}
	return out, nil
}
