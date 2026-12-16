package evaluation

import (
	"encoding/json"

	"danny.vn/trachuan/internal/exactjson"
)

func sameMRRRecipes(a, b *Report) bool {
	for _, key := range []string{"query", "document", "chunk", "lexical"} {
		if a.Recipes[key] == "" || a.Recipes[key] != b.Recipes[key] {
			return false
		}
	}
	before, after := b.RetrievalRecipe, a.RetrievalRecipe
	if len(before) == 0 && b.Version == 1 && a.Recipes["retrieval"] != "" && a.Recipes["retrieval"] == b.Recipes["retrieval"] {
		before = after
	}
	x, ok := comparisonRecipe(after)
	if !ok {
		return false
	}
	y, ok := comparisonRecipe(before)
	return ok && exactjson.EqualJSON(x, y)
}

func comparisonRecipe(data json.RawMessage) (json.RawMessage, bool) {
	var fields map[string]json.RawMessage
	if !exactjson.EqualJSON(data, data) || json.Unmarshal(data, &fields) != nil || fields == nil {
		return nil, false
	}
	var abstention map[string]json.RawMessage
	if json.Unmarshal(fields["abstention"], &abstention) != nil || abstention == nil {
		return nil, false
	}
	delete(abstention, "calibration_sha256")
	encoded, err := json.Marshal(abstention)
	if err != nil {
		return nil, false
	}
	fields["abstention"] = encoded
	encoded, err = json.Marshal(fields)
	return encoded, err == nil
}
