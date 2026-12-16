package build

import (
	"encoding/json"

	"danny.vn/trachuan/internal/exactjson"
)

type evaluateStepRecipe struct {
	Name       string `json:"name"`
	Version    int    `json:"version"`
	Parameters struct {
		Limit          int    `json:"limit"`
		Metrics        int    `json:"metrics"`
		Invariant      int    `json:"invariant"`
		RestoredEdges  int    `json:"restored_edges"`
		Downstream     int    `json:"downstream"`
		Floors         int    `json:"floors"`
		PreviousReport string `json:"previous_report"`
	} `json:"parameters"`
}

func validEvaluateStepRecipe(raw []byte) bool {
	var typed evaluateStepRecipe
	return exactjson.ValidRecipe(raw) && json.Unmarshal(raw, &typed) == nil && exactjson.MatchesJSON(raw, typed)
}
