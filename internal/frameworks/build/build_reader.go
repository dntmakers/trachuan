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

func storedBuildRecipe(base string, frozen *snapshotParseInputs) (recipe, error) {
	step, err := frozen.artifactState().capture(base, "build")
	if err != nil {
		return recipe{}, err
	}
	expected := buildRecipe()
	switch step.manifest.Recipe.Version {
	case 2:
	case 4:
		families, familyErr := registryFamilies(frozen.registry)
		if familyErr != nil {
			return recipe{}, familyErr
		}
		expected = expectedFourBuild(families)
	default:
		return recipe{}, fmt.Errorf("build manifest mismatch")
	}
	var root map[string]json.RawMessage
	if _, err = exactjson.CanonicalJSON(step.raw); err != nil || json.Unmarshal(step.raw, &root) != nil || !exactjson.MatchesJSON(root["recipe"], expected) {
		return recipe{}, fmt.Errorf("build manifest mismatch")
	}
	return expected, nil
}
