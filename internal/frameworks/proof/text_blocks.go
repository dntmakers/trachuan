//go:build frameworksproof

package proof

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func checkTextBlocks(steps map[string]json.RawMessage) error {
	if len(steps) != len(originalSteps) {
		return errNoTextBlocks
	}
	versions := make(map[string]int64, len(originalSteps))
	parameters := make(map[string]map[string]json.RawMessage, len(originalSteps))
	for _, step := range originalSteps {
		var ok bool
		if versions[step], parameters[step], ok = decodeStepRecipe(step, steps[step]); !ok {
			return errNoTextBlocks
		}
	}
	schema, schemaOK := decodeCount(parameters["build"]["schema_version"])
	record, recordOK := decodeString(parameters["parse"]["schema"])
	made := steprecipe.Combination{Schema: int(schema), Snapshot: int(versions["snapshot"]), Parse: int(versions["parse"]), Record: record}
	if !schemaOK || !recordOK || made != (steprecipe.Combination{Schema: 3, Snapshot: 4, Parse: 8, Record: "controls/2"}) {
		return errNoTextBlocks
	}
	return nil
}

func decodeStepRecipe(step string, raw json.RawMessage) (int64, map[string]json.RawMessage, bool) {
	recipe, err := closedObject(raw, "name", "version", "parameters")
	if err != nil {
		return 0, nil, false
	}
	name, nameOK := decodeString(recipe["name"])
	version, versionOK := decodeCount(recipe["version"])
	parameters, err := exactjson.Object(recipe["parameters"])
	return version, parameters, nameOK && name == step && versionOK && err == nil
}

var errNoTextBlocks = fail(CodeFreeze, errors.New("release was not made with text blocks"))
