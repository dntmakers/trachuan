//go:build frameworksproof

package build

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

const (
	ProofBaselineMode = "proof-retrieval-2"
	ProofTrialMode    = "trial-retrieval-4"
)

type PairVerifier = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error)

func (o RunOptions) WithPairVerifier(verify PairVerifier) RunOptions {
	o.verifyPredecessor = verify
	return o
}

type ProofCalibrationPolicy struct {
	Name                 string  `json:"name"`
	PairVersion          int     `json:"pair_version"`
	PublicEngineSHA256   string  `json:"public_engine_sha256"`
	EntitledEngineSHA256 *string `json:"entitled_engine_sha256"`
}

type ProofRelease struct {
	Mode              string
	ManifestSHA256    string
	Inputs            map[string]*string
	Outputs           map[string]string
	Versions          [][2]string
	Recipes           map[string]json.RawMessage
	RetrievalDraft    json.RawMessage
	CalibrationPolicy ProofCalibrationPolicy
	LawReleases       json.RawMessage
	manifest          manifest
}

type ProofBuildInfo struct {
	RecipeVersion  int
	DumpSHA256     string
	DumpSize       int64
	IdentitySHA256 string
	Dense          json.RawMessage
}

func ProofWorkDir(path string) (string, error) {
	checked, err := checkedDir(path)
	if err != nil {
		return "", err
	}
	if checked != path {
		return "", unsafePathError{fmt.Errorf("work directory is not its real path")}
	}
	return checked, nil
}

func ReadProofRelease(base string, table parse.Table, marker, snapshotManifest []byte, snapshotOnly bool) (ProofRelease, error) {
	checked, err := checkedDir(base)
	if err != nil {
		return ProofRelease{}, err
	}
	if checked != base {
		return ProofRelease{}, unsafePathError{fmt.Errorf("release directory is not its real path")}
	}
	if snapshotOnly {
		entries, readErr := os.ReadDir(base)
		if readErr != nil {
			return ProofRelease{}, proofFailure("io", hide("read release directory", readErr))
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return ProofRelease{}, unsafePathError{fmt.Errorf("release directory contains symlink")}
			}
			switch entry.Name() {
			case ".lock", runModeFile, "snapshot":
			default:
				return ProofRelease{}, proofFailure("freeze", fmt.Errorf("release holds state after snapshot"))
			}
		}
	}
	var version int
	switch string(marker) {
	case ProofBaselineMode + "\n":
		version = 2
	case trialMode:
		version = 4
	default:
		return ProofRelease{}, proofFailure("freeze", fmt.Errorf("release mode is not a proof mode"))
	}
	frozen, err := readSnapshotWithManifest(base, table, snapshotManifest)
	if err != nil {
		return ProofRelease{}, proofSnapshotFailure(err)
	}
	if err = checkProofSnapshotInputs(frozen); err != nil {
		return ProofRelease{}, err
	}
	inputs, err := snapshotInputsFrozen(frozen)
	if err == nil {
		err = validateFrozenSnapshot(frozen, stepRecipe("snapshot"), inputs)
	}
	if err != nil {
		return ProofRelease{}, proofSnapshotFailure(err)
	}
	bound := frozen.manifest.Inputs[runModeFile]
	if bound == nil || *bound != digest(marker) || frozen.outputs[runModeFile] != digest(marker) {
		return ProofRelease{}, proofFailure("input_changed", fmt.Errorf("release mode binding changed"))
	}
	recipes, draft, policy, err := proofRecipes(frozen, version)
	if err != nil {
		return ProofRelease{}, err
	}
	lawReleases, err := proofLawReleases(frozen.manifest.LawReleases)
	if err != nil {
		return ProofRelease{}, err
	}
	versions := [][2]string{}
	for _, v := range releaseVersions(frozen.registry) {
		versions = append(versions, [2]string{v.Code, v.Version})
	}
	slices.SortFunc(versions, func(a, b [2]string) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	return ProofRelease{
		Mode:              string(marker[:len(marker)-1]),
		ManifestSHA256:    frozen.manifestHash,
		Inputs:            frozen.manifest.Inputs,
		Outputs:           frozen.outputs,
		Versions:          versions,
		Recipes:           recipes,
		RetrievalDraft:    draft,
		CalibrationPolicy: policy,
		LawReleases:       lawReleases,
		manifest:          frozen.manifest,
	}, nil
}

func (r ProofRelease) SameExceptMode(other ProofRelease) bool {
	left, leftErr := json.Marshal(withoutRunMode(r.manifest))
	right, rightErr := json.Marshal(withoutRunMode(other.manifest))
	return leftErr == nil && rightErr == nil && equalJSON(left, right)
}

func ReadProofBuild(raw []byte) (ProofBuildInfo, error) {
	m, err := decodeBuildManifest(raw)
	if err != nil {
		return ProofBuildInfo{}, proofFailure("binding", err)
	}
	dense, err := json.Marshal(m.Recipe.Parameters["dense_recipe"])
	if err != nil {
		return ProofBuildInfo{}, proofFailure("runtime", err)
	}
	if _, err = steprecipe.DecodeDense(dense); err != nil {
		return ProofBuildInfo{}, proofFailure("runtime", err)
	}
	canonical, err := exactjson.CanonicalJSON(dense)
	if err != nil {
		return ProofBuildInfo{}, proofFailure("runtime", err)
	}
	return ProofBuildInfo{
		RecipeVersion:  m.Recipe.Version,
		DumpSHA256:     m.Dump.SHA256,
		DumpSize:       m.Dump.Size,
		IdentitySHA256: m.Downstream.IdentitySHA256,
		Dense:          canonical,
	}, nil
}

func checkProofSnapshotInputs(frozen *snapshotParseInputs) error {
	for _, name := range []string{"trachuan/golden.csv", "trachuan/golden-review.yaml", "sources/frameworks-floors.yaml", "trachuan/floors.yaml"} {
		if _, ok := frozen.outputs[name]; !ok {
			return proofFailure("freeze", fmt.Errorf("snapshot missing required %s", name))
		}
	}
	golden, err := frozen.read("trachuan/golden.csv", false)
	if err != nil {
		return proofSnapshotFailure(err)
	}
	if _, err = goldenColumns(csv.NewReader(bytes.NewReader(golden))); err != nil {
		return proofFailure("freeze", err)
	}
	if _, err = frozen.read("trachuan/golden-review.yaml", false); err != nil {
		return proofSnapshotFailure(err)
	}
	for _, name := range []string{"sources/frameworks-floors.yaml", "trachuan/floors.yaml"} {
		raw, readErr := frozen.read(name, false)
		if readErr != nil {
			return proofSnapshotFailure(readErr)
		}
		if _, parseErr := parseFloors(raw); parseErr != nil {
			return proofFailure("freeze", parseErr)
		}
	}
	return nil
}

func proofRecipes(frozen *snapshotParseInputs, version int) (map[string]json.RawMessage, json.RawMessage, ProofCalibrationPolicy, error) {
	built, err := buildRecipeFor(version, frozen.registry)
	if err != nil {
		return nil, nil, ProofCalibrationPolicy{}, proofFailure("freeze", err)
	}
	values := map[string]any{"build": built, "snapshot": frozen.manifest.Recipe}
	for _, step := range []string{"parse", "relate", "chunk", "embed", "evaluate"} {
		values[step] = stepRecipe(step)
	}
	recipes := make(map[string]json.RawMessage, len(values))
	for name, value := range values {
		canonical, canonicalErr := canonicalValue(value)
		if canonicalErr != nil {
			return nil, nil, ProofCalibrationPolicy{}, proofFailure("internal", canonicalErr)
		}
		recipes[name] = canonical
	}
	draftRaw, err := canonicalValue(built.Parameters["retrieval_recipe"])
	if err != nil {
		return nil, nil, ProofCalibrationPolicy{}, proofFailure("internal", err)
	}
	draft, err := steprecipe.DecodeRetrieval(draftRaw)
	if err != nil {
		return nil, nil, ProofCalibrationPolicy{}, proofFailure("internal", err)
	}
	name, _ := built.Parameters["calibration"].(string)
	dense, lex := denseRecipe(), lexical.Recipe1()
	policy := ProofCalibrationPolicy{
		Name:               name,
		PairVersion:        1,
		PublicEngineSHA256: steprecipe.CalibrationHash(draft, dense, lex),
	}
	if version == 4 {
		policy.PairVersion = 2
		entitled := steprecipe.EntitledCalibrationHash(draft, dense, lex)
		policy.EntitledEngineSHA256 = &entitled
	}
	return recipes, draftRaw, policy, nil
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
