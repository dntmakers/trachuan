package build

import (
	"bytes"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func parseRecipeOCR(r recipe, table parse.Table, gate int) (recipe, error) {
	if table == nil {
		return recipe{}, fmt.Errorf("missing parser table")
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
	r.Version, r.Parameters = 5+gate, params
	return r, nil
}
