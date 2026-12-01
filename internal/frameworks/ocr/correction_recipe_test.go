package ocr

import (
	"encoding/json"
	"testing"
)

func TestCorrectionRecipe_PinnedBytes(t *testing.T) {
	data, _, err := encodeCorrectionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	var recipe struct {
		Brief       string `json:"brief_sha256"`
		Instruction string `json:"instruction_sha256"`
		Schema      string `json:"schema_sha256"`
	}
	if err := json.Unmarshal(data, &recipe); err != nil {
		t.Fatal(err)
	}
	if recipe.Brief != "522baab1125a93cf50113a0c0133c685bfa199f9898069fb2c25adeb1ebdded4" || recipe.Instruction != "92543e527587d76e151e0c355893f2d5eef964ed4965e4ec0a06caaa49388907" || recipe.Schema != "6b2992ef449d0458503c3abe11d13ab5eb8bb2fcba8639f0139aa2f732d01ad3" {
		t.Fatalf("pinned bytes changed: %s", data)
	}
}
