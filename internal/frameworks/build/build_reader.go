package build

import (
	"encoding/json"
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func expectedFourBuild(families [][2]string) recipe {
	expected := buildRecipe()
	expected.Version = 4
	draft := expected.Parameters["retrieval_recipe"].(map[string]any)
	draft["version"] = 4
	draft["families"] = families
	a := draft["abstention"].(map[string]any)
	a["entitled_threshold"] = a["threshold"]
	return expected
}

func registryFamilies(reg *registry.Registry) ([][2]string, error) {
	byCode := map[string]string{}
	if reg == nil {
		return nil, fmt.Errorf("missing frozen registry")
	}
	for _, v := range releaseVersions(reg) {
		family := steprecipe.RetrievalFamily(v.Code, v.CitationScheme == "cis-benchmark")
		if prior, ok := byCode[v.Code]; ok && prior != family {
			return nil, fmt.Errorf("conflicting retrieval families")
		}
		byCode[v.Code] = family
	}
	if len(byCode) == 0 {
		return nil, fmt.Errorf("missing retrieval families")
	}
	codes := make([]string, 0, len(byCode))
	for code := range byCode {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	families := make([][2]string, 0, len(codes))
	for _, code := range codes {
		families = append(families, [2]string{code, byCode[code]})
	}
	return families, nil
}

func buildRecipeFor(version int, reg *registry.Registry) (recipe, error) {
	switch version {
	case 2:
		return buildRecipe(), nil
	case 4:
		families, err := registryFamilies(reg)
		if err != nil {
			return recipe{}, err
		}
		return expectedFourBuild(families), nil
	default:
		return recipe{}, fmt.Errorf("build manifest mismatch")
	}
}

const proofModeName = "proof-retrieval-2"

func buildMode(frozen *snapshotParseInputs, version int) (bool, error) {
	mode, bound := frozen.outputs[runModeFile]
	input, inputBound := frozen.manifest.Inputs[runModeFile]
	if inputBound != bound || bound && (input == nil || *input != mode) {
		return false, fmt.Errorf("build run mode mismatch")
	}
	if bound {
		checked, err := frozen.hash(runModeFile, false)
		if err != nil || checked == nil || *checked != mode {
			return false, fmt.Errorf("build run mode mismatch")
		}
	}
	switch {
	case !bound && version == buildRecipe().Version:
		return false, nil
	case bound && mode == digest([]byte(trialMode)) && version == 4:
		return false, nil
	case bound && mode == digest([]byte(proofModeName+"\n")) && version == buildRecipe().Version:
		return true, nil
	default:
		return false, fmt.Errorf("build run mode mismatch")
	}
}

func storedBuildRecipe(base string, frozen *snapshotParseInputs) (recipe, error) {
	step, err := frozen.artifactState().capture(base, "build")
	if err != nil {
		return recipe{}, err
	}
	expected, err := buildRecipeFor(step.manifest.Recipe.Version, frozen.registry)
	if err != nil {
		return recipe{}, err
	}
	var root map[string]json.RawMessage
	if _, err = exactjson.CanonicalJSON(step.raw); err != nil || json.Unmarshal(step.raw, &root) != nil ||
		!exactjson.MatchesJSON(root["recipe"], expected) {
		return recipe{}, fmt.Errorf("build manifest mismatch")
	}
	if _, _, err = decodeBuildRecipe(root["recipe"]); err != nil {
		return recipe{}, fmt.Errorf("build manifest mismatch")
	}
	m, _, err := readBoundBuild(base, frozen)
	if err != nil {
		return recipe{}, err
	}
	if !sameRecipe(m.Recipe, step.manifest.Recipe) {
		return recipe{}, fmt.Errorf("build manifest mismatch")
	}
	return expected, nil
}

func (o RunOptions) runBuildRecipe(base string, frozen *snapshotParseInputs, exists bool) (recipe, error) {
	if _, err := frozen.catalogProvenance(base); err != nil {
		return recipe{}, err
	}
	if exists {
		r, err := storedBuildRecipe(base, frozen)
		if err != nil {
			return recipe{}, fmt.Errorf("inputs or recipe changed: %w", err)
		}
		return r, nil
	}
	if o.TrialRetrieval4 {
		return buildRecipeFor(4, frozen.registry)
	}
	return buildRecipe(), nil
}
