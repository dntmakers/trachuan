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
	dense, err := retrieval.DecodeDenseRecipe(raw)
	if err != nil {
		return retrieval.DenseRecipe{}, err
	}
	document, query := dense.Document, dense.Query
	if dense.Version != 1 || dense.DocumentHash != document.Hash() || dense.QueryHash != query.Hash() ||
		dense.Model != document.Model || dense.Dimensions != document.Dimensions ||
		!fixedFieldsMatch(document, embedding.DocumentRecipe1()) || !fixedFieldsMatch(query, embedding.QueryRecipe1()) ||
		document.Model != query.Model || document.ResolvedRevision != query.ResolvedRevision ||
		document.TokenizerSHA256 != query.TokenizerSHA256 || document.Dimensions != query.Dimensions {
		return retrieval.DenseRecipe{}, fmt.Errorf("invalid dense recipe")
	}
	return dense, nil
}

func fixedFieldsMatch(report, side embedding.Recipe) bool {
	if report.Model == "" || report.Dimensions < 1 || report.TokenCap < 1 {
		return false
	}
	side.Model, side.Revision, side.ResolvedRevision = report.Model, report.Revision, report.ResolvedRevision
	side.TokenizerRevision, side.TokenizerSHA256, side.WeightsSHA256 = report.TokenizerRevision, report.TokenizerSHA256, report.WeightsSHA256
	side.Dimensions, side.TokenCap = report.Dimensions, report.TokenCap
	side.Language, side.TokenizerLibrary, side.RuntimeLibrary = report.Language, report.TokenizerLibrary, report.RuntimeLibrary
	return report == side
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
