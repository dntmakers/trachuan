//go:build frameworksproof

package build

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func ProofDumpPair(dense json.RawMessage) (json.RawMessage, error) {
	if _, err := steprecipe.DecodeDense(dense); err != nil {
		return nil, proofFailure("runtime", err)
	}
	canonical, err := exactjson.CanonicalJSON(dense)
	if err != nil {
		return nil, proofFailure("runtime", err)
	}
	return canonical, nil
}

func checkRecordedPair(manifest []byte) error {
	var step struct {
		Recipe struct {
			Parameters map[string]json.RawMessage `json:"parameters"`
		} `json:"recipe"`
	}
	if err := json.Unmarshal(manifest, &step); err != nil {
		return proofFailure("binding", err)
	}
	dense, ok := step.Recipe.Parameters["dense_recipe"]
	if !ok {
		return proofFailure("binding", errors.New("recorded build recipe names no dense recipe"))
	}
	_, err := ProofDumpPair(dense)
	return err
}
