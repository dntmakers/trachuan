package evaluation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval"
)

const maxReportDepth = 1000

func DecodeReport(data []byte) (Report, error) {
	if err := rejectDuplicateReportKeys(data); err != nil {
		return Report{}, err
	}
	if err := exactjson.CheckRecipeEnvelope(data, maxReportDepth, false, []string{"retrieval_recipe"}); err != nil {
		return Report{}, fmt.Errorf("decode report: %w", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return Report{}, fmt.Errorf("decode report fields: %w", err)
	}
	calibrationRaw := root["calibration"]
	delete(root, "calibration")
	clean, err := json.Marshal(root)
	if err != nil {
		return Report{}, fmt.Errorf("encode report fields: %w", err)
	}
	var report Report
	if err = json.Unmarshal(clean, &report); err != nil {
		return Report{}, fmt.Errorf("decode report: %w", err)
	}
	if calibrationRaw != nil {
		root["calibration"] = calibrationRaw
	}
	var recipe retrieval.Recipe
	if len(report.RetrievalRecipe) != 0 {
		var err error
		if recipe, err = retrieval.DecodeRecipe(report.RetrievalRecipe); err != nil {
			var typed retrieval.Recipe
			if decodeErr := json.Unmarshal(report.RetrievalRecipe, &typed); decodeErr != nil {
				return Report{}, fmt.Errorf("invalid report retrieval recipe: %w: %v", err, decodeErr)
			}
			return Report{}, fmt.Errorf("invalid report retrieval recipe: %w", err)
		}
	}
	if !exactjson.ExactFieldNames(root, []string{"retrieval_recipe", "calibration"}) {
		return Report{}, fmt.Errorf("invalid report recipe field name")
	}
	if raw := root["calibration"]; len(raw) != 0 && string(raw) != "null" {
		calibration, err := DecodeCalibration(raw)
		if err != nil {
			return Report{}, fmt.Errorf("decode report calibration: %w", err)
		}
		if threshold := calibration["threshold"]; len(threshold) != 0 && len(report.RetrievalRecipe) != 0 {
			if recipe.Abstention.Threshold == nil || !exactjson.MatchesJSON(threshold, *recipe.Abstention.Threshold) {
				return Report{}, fmt.Errorf("report calibration threshold differs from recipe")
			}
		}
		report.Calibration = raw
	}
	return report, nil
}

func UnmarshalStrict(data []byte, value any) error {
	if err := rejectDuplicateKeys(data); err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("decode report: %w", err)
	}
	return nil
}

func rejectDuplicateKeys(data []byte) error { return scanJSONKeys(data, false, maxReportDepth) }

func rejectDuplicateReportKeys(data []byte) error { return scanJSONKeys(data, true, maxReportDepth) }

func scanJSONKeys(data []byte, allNumbers bool, maxDepth int) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("decode report: invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return scanValue(d, 0, maxDepth, allNumbers)
}

func foldKey(key string) string {
	var out strings.Builder
	for _, r := range key {
		least := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			least = min(least, next)
		}
		out.WriteRune(least)
	}
	return out.String()
}

func scanValue(d *json.Decoder, depth, maxDepth int, allNumbers bool) error {
	if depth > maxDepth {
		return fmt.Errorf("decode report: nesting deeper than %d", maxDepth)
	}
	token, err := d.Token()
	if err != nil {
		return fmt.Errorf("decode report: %w", err)
	}
	delim, ok := token.(json.Delim)
	if !ok {
		if number, isNumber := token.(json.Number); isNumber && (allNumbers || strings.ContainsAny(string(number), ".eE")) {
			if f, parseErr := strconv.ParseFloat(string(number), 64); parseErr != nil || math.IsInf(f, 0) {
				return fmt.Errorf("decode report: non-finite number %s", number)
			}
		}
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]string{}
		for d.More() {
			keyToken, keyErr := d.Token()
			if keyErr != nil {
				return fmt.Errorf("decode report: %w", keyErr)
			}
			key, isString := keyToken.(string)
			if !isString {
				return fmt.Errorf("decode report: invalid object key")
			}
			if other, dup := seen[foldKey(key)]; dup {
				return fmt.Errorf("decode report: duplicate JSON field %q (also %q)", key, other)
			}
			seen[foldKey(key)] = key
			if err = scanValue(d, depth+1, maxDepth, allNumbers); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err = scanValue(d, depth+1, maxDepth, allNumbers); err != nil {
				return err
			}
		}
	}
	if _, err = d.Token(); err != nil {
		return fmt.Errorf("decode report: %w", err)
	}
	return nil
}
