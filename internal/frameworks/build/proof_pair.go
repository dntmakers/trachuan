//go:build frameworksproof

package build

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
)

type PairOrigin string

const (
	SelectedPair PairOrigin = "freeze"
	StoredPair   PairOrigin = "binding"
	ServicePair  PairOrigin = "runtime"
)

func ProofDumpPair(dense json.RawMessage) (json.RawMessage, error) {
	return canonicalPair(dense, SelectedPair)
}

func canonicalPair(dense json.RawMessage, origin PairOrigin) (json.RawMessage, error) {
	if _, err := DecodeProofPair(dense, origin); err != nil {
		return nil, err
	}
	canonical, err := exactjson.CanonicalJSON(dense)
	if err != nil {
		return nil, proofFailure(string(origin), err)
	}
	return canonical, nil
}

func DecodeProofPair(raw []byte, origin PairOrigin) (retrieval.DenseRecipe, error) {
	dense, err := retrieval.DecodeDenseRecipe(raw)
	if err != nil {
		return retrieval.DenseRecipe{}, proofFailure(string(origin), err)
	}
	if err = CheckProofPair(dense, origin); err != nil {
		return retrieval.DenseRecipe{}, err
	}
	return dense, nil
}

func ProofWriterPair() (retrieval.DenseRecipe, error) {
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return retrieval.DenseRecipe{}, proofFailure("internal", err)
	}
	writer := registry.Writer()
	return retrieval.DenseRecipe{
		Version: 1, Model: writer.Document.Model, Dimensions: writer.Document.Dimensions,
		Document: writer.Document, DocumentHash: writer.Hashes().Document,
		Query: writer.Query, QueryHash: writer.Hashes().Query,
	}, nil
}

func CheckProofPair(dense retrieval.DenseRecipe, origin PairOrigin) error {
	writer, err := ProofWriterPair()
	if err != nil {
		return err
	}
	if dense != writer {
		return proofFailure(string(origin), errors.New("another embedding pair than the writer"))
	}
	return nil
}

func recordedPair(raw []byte, origin PairOrigin) (json.RawMessage, error) {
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
	return canonicalPair(dense, origin)
}
