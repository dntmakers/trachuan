package evaluation

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func decodePreviousReport(data []byte) (Report, error) {
	if err := rejectDuplicateReportKeys(data); err != nil {
		return Report{}, fmt.Errorf("previous report: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Report{}, fmt.Errorf("decode previous report: %w", err)
	}
	delete(fields, "warning_cases")
	clean, err := json.Marshal(fields)
	if err != nil {
		return Report{}, fmt.Errorf("encode previous report: %w", err)
	}
	calibration := fields["calibration"]
	delete(fields, "calibration")
	legacyData, err := json.Marshal(fields)
	if err != nil {
		return Report{}, fmt.Errorf("encode previous report: %w", err)
	}
	var legacy any
	if err = json.Unmarshal(legacyData, &legacy); err != nil {
		return Report{}, fmt.Errorf("decode previous report: %w", err)
	}
	if root, ok := legacy.(map[string]any); ok && len(calibration) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(calibration))
		decoder.UseNumber()
		var value any
		if err = decoder.Decode(&value); err != nil {
			return Report{}, fmt.Errorf("decode previous report calibration: %w", err)
		}
		root["calibration"] = value
	}
	if err = visitObjects(legacy, rejectRemovedOverrides); err != nil {
		return Report{}, err
	}
	var wire struct {
		Version int `json:"version"`
	}
	if err = json.Unmarshal(clean, &wire); err != nil {
		return Report{}, fmt.Errorf("decode previous report: %w", err)
	}
	if wire.Version >= 2 {
		if err = validatePreviousMRR(legacy); err != nil {
			return Report{}, err
		}
	}
	report, err := DecodeReport(clean)
	if err != nil {
		return Report{}, fmt.Errorf("decode previous report: %w", err)
	}
	if root, ok := legacy.(map[string]any); ok {
		scanned := make(map[string]any, len(root))
		for key, value := range root {
			if key != "retrieval_recipe" {
				scanned[key] = value
			}
		}
		report.carriesOverride = carriesResearchOverride(scanned)
	}
	if report.Version >= 2 && report.Version <= 4 {
		if root, ok := legacy.(map[string]any); ok {
			if rows, ok := root["rejections"].([]any); ok {
				for _, row := range rows {
					fields, ok := row.(map[string]any)
					if !ok || len(fields) != 3 {
						return Report{}, fmt.Errorf("invalid previous rejection fields")
					}
					for _, key := range []string{"case_id", "reason", "passed"} {
						if _, ok := fields[key]; !ok {
							return Report{}, fmt.Errorf("invalid previous rejection fields")
						}
					}
				}
			}
		}
	}
	if err = validatePreviousFloorFields(clean); err != nil {
		return Report{}, err
	}
	return report, nil
}

func visitObjects(value any, visit func(map[string]any) error) error {
	switch fields := value.(type) {
	case map[string]any:
		if err := visit(fields); err != nil {
			return err
		}
		for _, child := range fields {
			if err := visitObjects(child, visit); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range fields {
			if err := visitObjects(child, visit); err != nil {
				return err
			}
		}
	}
	return nil
}

func rejectRemovedOverrides(fields map[string]any) error {
	if marker, present := fields["merge_siblings"]; present && marker != nil {
		enabled, ok := marker.(bool)
		if !ok {
			return fmt.Errorf("invalid previous merge_siblings marker")
		}
		if enabled {
			return fmt.Errorf("incompatible previous sibling merge override: merge_siblings:true is a research override")
		}
	}
	if policy, present := fields["historical_policy"]; present && policy != nil {
		return fmt.Errorf("incompatible previous historical_policy override: the research override was removed")
	}
	return nil
}

func carriesResearchOverride(value any) bool {
	switch fields := value.(type) {
	case map[string]any:
		for key, child := range fields {
			switch key {
			case "cap_override", "article_cap_override", "non_current_tail":
				if child != nil {
					return true
				}
			case "not_yet_eligible":
				if child != false {
					return true
				}
			}
			if carriesResearchOverride(child) {
				return true
			}
		}
	case []any:
		for _, child := range fields {
			if carriesResearchOverride(child) {
				return true
			}
		}
	case string:
		return fields == "research_override"
	}
	return false
}
