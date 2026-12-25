package evaluation

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
)

func DecodeCalibration(data []byte) (map[string]json.RawMessage, error) {
	if err := scanJSONKeys(data, true, 10000); err != nil {
		return nil, fmt.Errorf("invalid calibration: %w", err)
	}
	if err := exactjson.CheckRecipeEnvelope(data, 10000, false, []string{"recipe"}, []string{"retrieval_recipe"}); err != nil {
		return nil, fmt.Errorf("invalid calibration: %w", err)
	}
	fields, err := exactjson.KeyObject(data)
	if err != nil || !exactjson.PrintableKeys(data) || !exactjson.ExactFieldNames(fields, []string{"status", "threshold"}) {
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
