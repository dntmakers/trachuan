package releasechange

import "encoding/json"

func validateSchema3Fields(fields map[string]json.RawMessage) error {
	required := []string{"schema", "bindings", "detectors", "findings", "new", "gone", "carried", "unmatched", "gap_policy", "stage_gaps"}
	if err := requiredFields(fields, required); err != nil {
		return err
	}
	var policy map[string]json.RawMessage
	if err := json.Unmarshal(fields["gap_policy"], &policy); err != nil {
		return refuse("invalid gap policy")
	}
	if err := requiredFields(policy, []string{"registry_sha256", "migrations"}); err != nil {
		return err
	}
	var migrations []map[string]json.RawMessage
	if err := json.Unmarshal(policy["migrations"], &migrations); err != nil {
		return refuse("invalid migrations")
	}
	for _, migration := range migrations {
		if err := requiredFields(migration, []string{"name", "kind", "mode"}); err != nil {
			return err
		}
	}
	var bindings map[string]json.RawMessage
	if err := json.Unmarshal(fields["bindings"], &bindings); err != nil {
		return refuse("invalid findings bindings")
	}
	if err := requiredFields(bindings, []string{"rel", "dump_sha256", "build_artifact_sha256", "report_sha256", "detector_registry_sha256", "predecessor_rel", "predecessor_findings_sha256", "stage_gaps_sha256", "evidence_recipe_sha256"}); err != nil {
		return err
	}
	var detectors map[string]map[string]json.RawMessage
	if err := json.Unmarshal(fields["detectors"], &detectors); err != nil {
		return refuse("invalid detectors")
	}
	for _, entry := range detectors {
		if err := requiredFields(entry, []string{"complete", "severity", "observed", "not_observable", "excluded"}); err != nil {
			return err
		}
	}
	var findings []map[string]json.RawMessage
	if err := json.Unmarshal(fields["findings"], &findings); err != nil {
		return refuse("invalid findings")
	}
	for _, finding := range findings {
		if err := requiredFields(finding, []string{"key", "detector", "subject", "discriminator", "fingerprint", "semantics", "severity", "first_rel", "status", "carried"}); err != nil {
			return err
		}
		var subject map[string]json.RawMessage
		if err := json.Unmarshal(finding["subject"], &subject); err != nil {
			return refuse("invalid finding subject")
		}
		if err := requiredFields(subject, []string{"type", "fields"}); err != nil {
			return err
		}
	}
	for key, raw := range fields {
		if key == "stage_gaps" {
			continue
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil || containsNull(value) {
			return refuse("null or invalid schema 3 field: %s", key)
		}
	}
	var decisions []map[string]json.RawMessage
	if err := json.Unmarshal(fields["unmatched"], &decisions); err != nil {
		return refuse("invalid unmatched decisions")
	}
	for _, decision := range decisions {
		if err := requiredFields(decision, []string{"id", "key", "fingerprint", "semantics", "first_rel"}); err != nil {
			return err
		}
	}
	return nil
}

func containsNull(value any) bool {
	if value == nil {
		return true
	}
	switch object := value.(type) {
	case []any:
		for _, child := range object {
			if containsNull(child) {
				return true
			}
		}
	case map[string]any:
		for _, child := range object {
			if containsNull(child) {
				return true
			}
		}
	}
	return false
}

func requiredFields(fields map[string]json.RawMessage, required []string) error {
	if len(fields) != len(required) {
		return refuse("invalid schema 3 object fields")
	}
	for _, key := range required {
		value, ok := fields[key]
		if !ok || string(value) == "null" {
			return refuse("missing or null schema 3 field: %s", key)
		}
	}
	return nil
}

func validateStageGapFields(data json.RawMessage) error {
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		return refuse("decode stage gap fields: %v", err)
	}
	for i, row := range rows {
		if len(row) != 5 {
			return refuse("stage gap row %d has missing fields", i)
		}
		for _, field := range []string{"stage", "item_key", "kind", "detail", "finding_key"} {
			value, ok := row[field]
			if !ok || (field != "finding_key" && string(value) == "null") {
				return refuse("stage gap row %d is missing or has null %s", i, field)
			}
		}
	}
	return nil
}
