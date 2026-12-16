package steprecipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"

	"danny.vn/trachuan/internal/exactjson"
)

type SnapshotRecipe struct {
	Name       string         `json:"name"`
	Version    int            `json:"version"`
	Parameters map[string]any `json:"parameters"`
}

func NewSnapshotRecipe() SnapshotRecipe {
	return SnapshotRecipe{Name: "snapshot", Version: 2, Parameters: map[string]any{
		"gap_kinds":       GapKinds(),
		"public_floors":   "sources/frameworks-floors.yaml",
		"previous_report": "trachuan/previous-report.json",
	}}
}

func ValidateSnapshotRecipe(raw []byte) error {
	invalid := func() error { return fmt.Errorf("invalid snapshot recipe") }
	if _, err := exactjson.CanonicalJSON(raw); err != nil {
		return invalid()
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil || len(root) != 3 || string(root["name"]) != `"snapshot"` {
		return invalid()
	}
	var version int
	if json.Unmarshal(root["version"], &version) != nil || version < 2 || version > 4 {
		return invalid()
	}
	selection := OCRSelection(version)
	count := 3
	if selection != 0 {
		count = 4
	}
	var params map[string]json.RawMessage
	if json.Unmarshal(root["parameters"], &params) != nil || len(params) != count {
		return invalid()
	}
	if string(params["public_floors"]) != `"sources/frameworks-floors.yaml"` || string(params["previous_report"]) != `"trachuan/previous-report.json"` {
		return invalid()
	}
	if selection != 0 && string(params["ocr_selection"]) != strconv.Itoa(selection) {
		return invalid()
	}
	var gaps map[string]GapRule
	if json.Unmarshal(params["gap_kinds"], &gaps) != nil || !reflect.DeepEqual(gaps, GapKinds()) {
		return invalid()
	}
	actual, err := exactjson.CanonicalJSON(params["gap_kinds"])
	encoded, marshalErr := json.Marshal(gaps)
	expected, canonicalErr := exactjson.CanonicalJSON(encoded)
	if err != nil || marshalErr != nil || canonicalErr != nil || !bytes.Equal(actual, expected) {
		return invalid()
	}
	return nil
}

func ValidPair(snapshot, parse int) bool {
	return snapshot == 2 && parse == 5 || snapshot == 3 && parse == 6 || snapshot == 4 && parse == 7
}

func OCRSelection(snapshot int) int {
	switch snapshot {
	case 3:
		return 1
	case 4:
		return 2
	}
	return 0
}

type GapRule struct {
	Class    string `json:"class"`
	Blocking string `json:"blocking"`
}

func GapKinds() map[string]GapRule {
	return map[string]GapRule{
		"knowledge_stale": {"public", "never"}, "mapping_unresolved": {"public", "never"}, "mapping_dropped": {"public", "never"},
		"title_missing": {"public", "licensed"}, "ocr_blocked": {"text", "always"},
		"ocr_flagged": {"text", "never"}, "text_incomplete": {"text", "never"},
		"chunk_omission": {"text", "never"}, "embedding_input_too_long": {"text", "never"},
		"embedding_input_bytes_exceeded": {"text", "never"},
	}
}
