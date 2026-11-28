package build

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func parseRecipeSix(r recipe, table parse.Table) (recipe, error) {
	data, err := json.Marshal(r.Parameters)
	if err != nil {
		return recipe{}, err
	}
	var params map[string]any
	if json.Unmarshal(data, &params) != nil {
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
	params["ocr_gate"], params["ocr_waivers"] = 1, 1
	r.Version, r.Parameters = 6, params
	return r, nil
}
