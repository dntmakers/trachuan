//go:build frameworksproof

package proof

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
)

func checkFrozenRecipes(work string, runs map[string]FrozenRecordedRun, pools map[string]FrozenPoolRecipes) error {
	for _, name := range slices.Sorted(maps.Keys(pools)) {
		for _, mode := range []FrozenModeRecipes{pools[name].Baseline, pools[name].Trial} {
			if err := checkTextBlocks(mode.Steps); err != nil {
				return err
			}
		}
	}
	for _, name := range []string{"two", "eight"} {
		recorded, err := recordedRecipes(work, runs[name])
		if err != nil {
			return err
		}
		if err = checkTextBlocks(recorded); err != nil {
			return err
		}
		if err = checkRecordedRecipes(recorded, pools[name].Baseline.Steps); err != nil {
			return err
		}
	}
	return nil
}

func recordedRecipes(work string, run FrozenRecordedRun) (map[string]json.RawMessage, error) {
	recipes := make(map[string]json.RawMessage, len(originalSteps))
	for _, step := range originalSteps {
		raw, err := ReadMember(work, run.Rel+"/"+step+"/manifest.json", run.Manifests[step], maxManifestBytes)
		if err != nil {
			return nil, err
		}
		manifest, err := exactjson.Object(raw)
		if err != nil {
			return nil, fail(CodeBinding, err)
		}
		recipes[step] = manifest["recipe"]
	}
	return recipes, nil
}

func checkRecordedRecipes(recorded, frozen map[string]json.RawMessage) error {
	if len(recorded) != len(originalSteps) || len(frozen) != len(originalSteps) {
		return errRecordedRecipes
	}
	for _, step := range originalSteps {
		left, right := recorded[step], frozen[step]
		if step == "build" {
			var err error
			if left, err = withoutLexicalRuntime(left); err != nil {
				return errRecordedRecipes
			}
			if right, err = withoutLexicalRuntime(right); err != nil {
				return errRecordedRecipes
			}
		}
		if !exactjson.EqualJSON(left, right) {
			return errRecordedRecipes
		}
	}
	return nil
}

var errRecordedRecipes = fail(CodeBinding, errors.New("recorded recipes differ from the frozen pool"))

func withoutLexicalRuntime(raw json.RawMessage) (json.RawMessage, error) {
	recipe, err := exactjson.Object(raw)
	if err != nil {
		return nil, err
	}
	parameters, err := exactjson.Object(recipe["parameters"])
	if err != nil {
		return nil, err
	}
	if _, ok := parameters["lexical_runtime"]; !ok {
		return nil, errors.New("missing lexical runtime")
	}
	delete(parameters, "lexical_runtime")
	if recipe["parameters"], err = json.Marshal(parameters); err != nil {
		return nil, err
	}
	return json.Marshal(recipe)
}
