//go:build frameworksproof

package build

import (
	"encoding/json"
	"fmt"
	"go/version"
	"regexp"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
)

var historicalSemverPattern = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?$`)

func validHistoricalLexicalRuntime(value any) (map[string]string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("invalid lexical runtime")
	}
	var pairs map[string]string
	if json.Unmarshal(raw, &pairs) != nil || !exactjson.MatchesJSON(raw, pairs) || len(pairs) != 2 {
		return nil, fmt.Errorf("invalid lexical runtime")
	}
	goVer, okGo := pairs["go"]
	textVer, okText := pairs["golang.org/x/text"]
	if !okGo || !okText || !version.IsValid(goVer) || strings.Contains(goVer, "-") || !historicalSemverPattern.MatchString(textVer) {
		return nil, fmt.Errorf("invalid lexical runtime")
	}
	return map[string]string{"go": goVer, "golang.org/x/text": textVer}, nil
}

func normalizeHistoricalBuildBytes(raw []byte) ([]byte, map[string]string, error) {
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid build manifest")
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(canonical, &root) != nil {
		return nil, nil, fmt.Errorf("invalid build manifest")
	}
	var recipeObj map[string]json.RawMessage
	if json.Unmarshal(root["recipe"], &recipeObj) != nil {
		return nil, nil, fmt.Errorf("invalid build recipe")
	}
	var paramsObj map[string]json.RawMessage
	if json.Unmarshal(recipeObj["parameters"], &paramsObj) != nil {
		return nil, nil, fmt.Errorf("invalid build recipe parameters")
	}
	var lexRaw any
	if json.Unmarshal(paramsObj["lexical_runtime"], &lexRaw) != nil {
		return nil, nil, fmt.Errorf("invalid lexical runtime")
	}
	lex, err := validHistoricalLexicalRuntime(lexRaw)
	if err != nil {
		return nil, nil, err
	}
	currentLex, err := json.Marshal(lexicalRuntime())
	if err != nil {
		return nil, nil, err
	}
	paramsObj["lexical_runtime"] = currentLex
	recipeObj["parameters"], err = json.Marshal(paramsObj)
	if err != nil {
		return nil, nil, err
	}
	root["recipe"], err = json.Marshal(recipeObj)
	if err != nil {
		return nil, nil, err
	}
	normalized, err := json.Marshal(root)
	if err != nil {
		return nil, nil, err
	}
	return normalized, lex, nil
}

func decodeHistoricalBuildManifest(raw []byte) (buildManifest, map[string]string, error) {
	normalized, lex, err := normalizeHistoricalBuildBytes(raw)
	if err != nil {
		return buildManifest{}, nil, err
	}
	m, err := decodeBuildManifest(normalized)
	if err != nil {
		return buildManifest{}, nil, err
	}
	m.Recipe.Parameters["lexical_runtime"] = lex
	return m, lex, nil
}

func extractRecipeLexicalRuntime(stepRaw []byte) (json.RawMessage, map[string]string, error) {
	canonical, err := exactjson.CanonicalJSON(stepRaw)
	if err != nil {
		return nil, nil, fmt.Errorf("recorded build manifest invalid")
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(canonical, &root) != nil {
		return nil, nil, fmt.Errorf("recorded build manifest invalid")
	}
	var recipeObj map[string]json.RawMessage
	if json.Unmarshal(root["recipe"], &recipeObj) != nil {
		return nil, nil, fmt.Errorf("recorded build recipe invalid")
	}
	var paramsObj map[string]json.RawMessage
	if json.Unmarshal(recipeObj["parameters"], &paramsObj) != nil {
		return nil, nil, fmt.Errorf("recorded build recipe invalid")
	}
	var lexRaw any
	if json.Unmarshal(paramsObj["lexical_runtime"], &lexRaw) != nil {
		return nil, nil, fmt.Errorf("invalid lexical runtime")
	}
	lex, err := validHistoricalLexicalRuntime(lexRaw)
	if err != nil {
		return nil, nil, err
	}
	return root["recipe"], lex, nil
}

func historicalBuildRecipe(base string, frozen *snapshotParseInputs) (recipe, map[string]string, error) {
	step, err := frozen.artifactState().capture(base, "build")
	if err != nil {
		return recipe{}, nil, err
	}
	if _, trial := frozen.outputs[runModeFile]; trial || step.manifest.Recipe.Version != 2 {
		return recipe{}, nil, fmt.Errorf("recorded build recipe mismatch")
	}
	recipeRaw, lex, err := extractRecipeLexicalRuntime(step.raw)
	if err != nil {
		return recipe{}, nil, err
	}
	expected, err := releaseBuildRecipe(base, frozen, 2)
	if err != nil {
		return recipe{}, nil, err
	}
	expected.Parameters["lexical_runtime"] = lex
	if !exactjson.MatchesJSON(recipeRaw, expected) {
		return recipe{}, nil, fmt.Errorf("recorded build recipe mismatch")
	}
	return expected, lex, nil
}

func historicalBuildJSONOutputs(files map[string][]byte) ([]byte, []byte, error) {
	var buildRaw, calRaw []byte
	for name, data := range files {
		if !strings.HasSuffix(name, ".json") || strings.Contains(name, "/") {
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(data, &obj) != nil {
			return nil, nil, fmt.Errorf("invalid build json output")
		}
		if _, isBuild := obj["dump"]; isBuild {
			if buildRaw != nil {
				return nil, nil, fmt.Errorf("duplicate build record output")
			}
			buildRaw = data
		} else {
			if calRaw != nil {
				return nil, nil, fmt.Errorf("unexpected build json output")
			}
			calRaw = data
		}
	}
	if buildRaw == nil {
		return nil, nil, fmt.Errorf("build record output missing")
	}
	return buildRaw, calRaw, nil
}

func validateHistoricalBuild(base string, frozen *snapshotParseInputs, expected recipe, dumpSize int64) (validatedBuild, error) {
	state := frozen.artifactState()
	step, err := state.capture(base, "build")
	if err != nil {
		return validatedBuild{}, err
	}
	buildRaw, calRaw, err := historicalBuildJSONOutputs(step.data.files)
	if err != nil {
		return validatedBuild{}, err
	}
	m, _, err := decodeHistoricalBuildManifest(buildRaw)
	if err != nil {
		return validatedBuild{}, err
	}
	dumpHash, err := state.hash(base, "build", "frameworks.dump")
	if err != nil {
		return validatedBuild{}, err
	}
	identityRaw, err := state.read(base, "build", downstreamIdentityOutput)
	if err != nil {
		return validatedBuild{}, err
	}
	changesRaw, err := state.read(base, "build", downstreamChangesOutput)
	if err != nil {
		return validatedBuild{}, err
	}
	if !sameRecipe(expected, m.Recipe) || dumpSize <= 0 || m.Dump.Size != dumpSize || m.Dump.SHA256 != dumpHash ||
		m.Downstream.IdentitySHA256 != digest(identityRaw) || m.Downstream.ChangesSHA256 != digest(changesRaw) {
		return validatedBuild{}, fmt.Errorf("build manifest mismatch")
	}
	if m.CalibrationSHA256 == "" && calRaw != nil {
		return validatedBuild{}, fmt.Errorf("unexpected calibration output")
	}
	if m.CalibrationSHA256 != "" && (calRaw == nil || digest(calRaw) != m.CalibrationSHA256) {
		return validatedBuild{}, fmt.Errorf("calibration output mismatch")
	}
	calManifest := m
	calParams := make(map[string]any, len(m.Recipe.Parameters))
	for k, v := range m.Recipe.Parameters {
		calParams[k] = v
	}
	calParams["lexical_runtime"] = lexicalRuntime()
	calManifest.Recipe.Parameters = calParams
	public, entitled, err := readCalibration(calRaw, calManifest, frozen.outputs["trachuan/golden.csv"])
	if err != nil {
		return validatedBuild{}, err
	}
	if public != nil {
		if err = validateCalibrationCases(base, frozen, public, m); err != nil {
			return validatedBuild{}, err
		}
	}
	return validatedBuild{
		manifest:      m,
		public:        public,
		entitled:      entitled,
		raw:           buildRaw,
		identityBytes: identityRaw,
		changesBytes:  changesRaw,
	}, nil
}

func proofLawReleases(releases *[]lawRelease) (json.RawMessage, error) {
	value := []lawRelease{}
	if releases != nil {
		value = *releases
	}
	canonical, err := canonicalValue(value)
	if err != nil {
		return nil, proofFailure("internal", err)
	}
	return canonical, nil
}

func canonicalValue(value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return exactjson.CanonicalJSON(raw)
}

func withoutRunMode(m manifest) manifest {
	inputs := make(map[string]*string, len(m.Inputs))
	for key, value := range m.Inputs {
		if key != runModeFile {
			inputs[key] = value
		}
	}
	outputs := make(map[string]string, len(m.Outputs))
	for key, value := range m.Outputs {
		if key != runModeFile {
			outputs[key] = value
		}
	}
	m.Inputs, m.Outputs = inputs, outputs
	return m
}

func proofSnapshotFailure(err error) error {
	if ProofFailureCode(err) == "unsafe_path" {
		return err
	}
	return proofFailure("input_changed", err)
}
