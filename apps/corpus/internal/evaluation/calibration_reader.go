package evaluation

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
)

func DecodeCalibration(data []byte) (map[string]json.RawMessage, error) {
	if err := rejectDuplicateReportKeys(data); err != nil {
		return nil, fmt.Errorf("invalid calibration: %w", err)
	}
	fields, err := exactjson.Object(data)
	if err != nil || !exactjson.ValidRecipe(data) || !exactjson.ExactFieldNames(fields, []string{"status", "threshold"}) {
		return nil, fmt.Errorf("invalid calibration object")
	}
	if threshold := fields["threshold"]; len(threshold) != 0 {
		var value float64
		if json.Unmarshal(threshold, &value) != nil || !exactjson.MatchesJSON(threshold, value) {
			return nil, fmt.Errorf("invalid calibration threshold")
		}
	}
	return fields, nil
}
