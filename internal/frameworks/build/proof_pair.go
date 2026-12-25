//go:build frameworksproof

package build

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
)

func ProofDumpPair(dense json.RawMessage) (json.RawMessage, error) {
	if _, err := DecodeProofPair(dense); err != nil {
		return nil, err
	}
	canonical, err := exactjson.CanonicalJSON(dense)
	if err != nil {
		return nil, proofFailure("freeze", err)
	}
	return canonical, nil
}

func DecodeProofPair(raw []byte) (retrieval.DenseRecipe, error) {
	dense, err := retrieval.DecodeDenseRecipe(raw)
	if err != nil {
		return retrieval.DenseRecipe{}, proofFailure("freeze", err)
	}
	if err = CheckProofPair(dense); err != nil {
		return retrieval.DenseRecipe{}, err
	}
	return dense, nil
}

func CheckProofPair(dense retrieval.DenseRecipe) error {
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return proofFailure("internal", err)
	}
	writer := registry.Writer()
	if dense != (retrieval.DenseRecipe{
		Version: 1, Model: writer.Document.Model, Dimensions: writer.Document.Dimensions,
		Document: writer.Document, DocumentHash: writer.Hashes().Document,
		Query: writer.Query, QueryHash: writer.Hashes().Query,
	}) {
		return proofFailure("freeze", errors.New("proof dump uses another embedding pair"))
	}
	return nil
}

func recordedPair(raw []byte) (json.RawMessage, error) {
	var manifest struct {
		Recipe struct {
			Parameters map[string]json.RawMessage `json:"parameters"`
		} `json:"recipe"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, proofFailure("binding", err)
	}
	dense, ok := manifest.Recipe.Parameters["dense_recipe"]
	if !ok {
		return nil, proofFailure("binding", errors.New("recorded build recipe names no dense recipe"))
	}
	return ProofDumpPair(dense)
}
