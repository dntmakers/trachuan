package build

import (
	"bytes"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
)

func DecodeBuildRecord(data []byte) (BuildRecord, error) {
	var record BuildRecord
	if err := exactjson.CheckRecipeEnvelope(data, 10000, true, []string{"dense_recipe"}, []string{"chunk_recipe"}, []string{"lexical_recipe"}, []string{"retrieval_recipe"}); err != nil {
		return BuildRecord{}, fmt.Errorf("decode build record: %w", err)
	}
	if _, err := exactjson.KeyObject(data); err != nil {
		return BuildRecord{}, fmt.Errorf("decode build record: %w", err)
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return BuildRecord{}, fmt.Errorf("decode build record: %w", err)
	}
	if _, err := retrieval.DecodePresentLawRecipes(presentRecipe(record.DenseRecipe), presentRecipe(record.ChunkRecipe), presentRecipe(record.LexicalRecipe), presentRecipe(record.RetrievalRecipe)); err != nil {
		return BuildRecord{}, err
	}
	return record, nil
}

func presentRecipe(raw json.RawMessage) []byte {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	return raw
}

func validateRecipeSet(dense, chunk, lexicalRaw, ranking []byte) error {
	_, err := retrieval.DecodeLawRecipeSet(dense, chunk, lexicalRaw, ranking)
	return err
}
