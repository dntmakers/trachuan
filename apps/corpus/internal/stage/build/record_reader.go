package build

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
)

func DecodeBuildRecord(data []byte) (BuildRecord, error) {
	var record BuildRecord
	fields, err := exactjson.Object(data)
	if err != nil {
		return BuildRecord{}, fmt.Errorf("decode build record: %w", err)
	}
	for _, key := range []string{"dense_recipe", "chunk_recipe", "lexical_recipe", "retrieval_recipe"} {
		if len(fields[key]) == 0 {
			return BuildRecord{}, fmt.Errorf("missing build %s", key)
		}
	}
	if err = json.Unmarshal(data, &record); err != nil {
		return BuildRecord{}, fmt.Errorf("decode build record: %w", err)
	}
	if err = validateRecipeSet(record.DenseRecipe, record.ChunkRecipe, record.LexicalRecipe, record.RetrievalRecipe); err != nil {
		return BuildRecord{}, err
	}
	return record, nil
}

func validateRecipeSet(dense, chunk, lexicalRaw, ranking []byte) error {
	_, err := retrieval.DecodeLawRecipeSet(dense, chunk, lexicalRaw, ranking)
	return err
}
