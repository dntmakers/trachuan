package build

import (
	"bytes"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func parseRecipeOCR(r recipe, table parse.Table, version int) (recipe, error) {
	if table == nil {
		return recipe{}, fmt.Errorf("missing parser table")
	}
	gate := steprecipe.OCRGate(version)
	if gate == 0 {
		return recipe{}, fmt.Errorf("invalid parse recipe")
	}
	data, err := json.Marshal(r.Parameters)
	if err != nil {
		return recipe{}, err
	}
	var params map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&params) != nil {
		return recipe{}, fmt.Errorf("invalid parse recipe")
	}
	bindings, ok := params["parsers"].([]any)
	if !ok {
		return recipe{}, fmt.Errorf("invalid parse recipe")
	}
	for _, value := range bindings {
		binding, ok := value.(map[string]any)
		if !ok {
			return recipe{}, fmt.Errorf("invalid parse recipe")
		}
		id, ok := binding["id"].(string)
		entry, found := table.Requirements(id)
		if !ok || !found {
			return recipe{}, fmt.Errorf("invalid parse recipe")
		}
		binding["ocr_pages"] = entry.OCRPages
	}
	params["ocr_gate"], params["ocr_waivers"] = gate, 1
	params["schema"] = steprecipe.RecordSchema(version)
	r.Version, r.Parameters = version, params
	return r, nil
}
