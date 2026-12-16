package steprecipe

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func Dense() retrieval.DenseRecipe {
	document, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	return retrieval.DenseRecipe{Version: 1, Model: document.Model, Dimensions: document.Dimensions, Document: document, DocumentHash: document.Hash(), Query: query, QueryHash: query.Hash()}
}

func DecodeDense(raw []byte) (retrieval.DenseRecipe, error) {
	expected := Dense()
	var typed retrieval.DenseRecipe
	if !exactjson.ValidRecipe(raw) || !exactjson.MatchesJSON(raw, expected) || json.Unmarshal(raw, &typed) != nil {
		return retrieval.DenseRecipe{}, fmt.Errorf("invalid dense recipe")
	}
	return expected, nil
}

func DecodeLexical(raw []byte) (lexical.Recipe, error) {
	expected := lexical.Recipe1()
	var typed lexical.Recipe
	if !exactjson.ValidRecipe(raw) || !exactjson.MatchesJSON(raw, expected) || json.Unmarshal(raw, &typed) != nil {
		return lexical.Recipe{}, fmt.Errorf("invalid lexical recipe")
	}
	return expected, nil
}

type Index struct {
	Dense     retrieval.DenseRecipe
	Lexical   lexical.Recipe
	Retrieval Retrieval
}

func DecodeIndex(dense, lexicalRaw, ranking []byte) (Index, error) {
	var i Index
	var err error
	if i.Dense, err = DecodeDense(dense); err != nil {
		return Index{}, err
	}
	if i.Lexical, err = DecodeLexical(lexicalRaw); err != nil {
		return Index{}, err
	}
	if i.Retrieval, err = DecodeRetrieval(ranking); err != nil {
		return Index{}, err
	}
	return i, nil
}
