package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func exactWire(raw []byte, want any) bool {
	data, err := json.Marshal(want)
	if err != nil {
		return false
	}
	expected, err := steprecipe.CanonicalJSON(data)
	if err != nil {
		return false
	}
	actual, err := steprecipe.CanonicalJSON(raw)
	return err == nil && bytes.Equal(actual, expected)
}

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
	switch step.manifest.Recipe.Version {
	case 2:
		return buildRecipe(), nil
	case 4:
		families, err := registryFamilies(frozen.registry)
		if err != nil {
			return recipe{}, err
		}
		expected := expectedFourBuild(families)
		var root map[string]json.RawMessage
		if _, err = steprecipe.CanonicalJSON(step.raw); err == nil && json.Unmarshal(step.raw, &root) == nil && exactWire(root["recipe"], expected) && sameRecipe(step.manifest.Recipe, expected) {
			return expected, nil
		}
	}
	return recipe{}, fmt.Errorf("build step recipe mismatch")
}
