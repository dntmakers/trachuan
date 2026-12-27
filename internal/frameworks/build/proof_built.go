//go:build frameworksproof

package build

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"danny.vn/trachuan/internal/exactjson"
)

type ProofArtifact struct {
	SHA256 string
	Size   int64
}

type ProofBuiltRun struct {
	Release           string
	Mode              string
	ProofMode         string
	Manifests         map[string][]byte
	Artifacts         map[string]ProofArtifact
	Recipes           map[string]json.RawMessage
	RetrievalDraft    json.RawMessage
	RetrievalRecipe   json.RawMessage
	LexicalRuntime    map[string]string
	CalibrationPolicy ProofCalibrationPolicy
	Public            CalibrationRecord
	Entitled          *CalibrationRecord
	Previous          *DownstreamPrevious
	CaseFileSHA256    string
	MappedCasesSHA256 string
	CaseCounts        []GoldenCaseCount
	Cases             []GoldenCase
	Controls          []Control
	Report            EvaluationReport
	ReportRaw         []byte
	Golden            []byte
	Sidecar           []byte
}

func ReadProofBuiltRun(ctx context.Context, base, rel string, options RunOptions) (ProofBuiltRun, error) {
	if err := ctx.Err(); err != nil {
		return ProofBuiltRun{}, err
	}
	run, err := readProofBuiltRun(ctx, base, rel, options)
	if err != nil {
		return ProofBuiltRun{}, proofRunFailure(err)
	}
	return run, nil
}

func readProofBuiltRun(ctx context.Context, base, rel string, options RunOptions) (ProofBuiltRun, error) {
	marker, manifests, err := readProofBuiltFiles(base)
	if err != nil {
		return ProofBuiltRun{}, err
	}
	if _, err = recordedPair(manifests["build"], StoredPair); err != nil {
		return ProofBuiltRun{}, err
	}
	if options.ParserTable, err = options.proofParserTable(); err != nil {
		return ProofBuiltRun{}, err
	}
	frozen, sizes, err := loadProofSteps(ctx, base, options, manifests)
	if err != nil {
		return ProofBuiltRun{}, err
	}
	if len(marker) == 0 || frozen.outputs[runModeFile] != digest(marker) {
		return ProofBuiltRun{}, fmt.Errorf("release mode binding changed")
	}
	expected, err := storedBuildRecipe(base, frozen)
	if err != nil {
		return ProofBuiltRun{}, err
	}
	if err = checkProofSteps(ctx, base, frozen, expected); err != nil {
		return ProofBuiltRun{}, err
	}
	stored, err := readStoredEvaluation(ctx, base, rel, frozen)
	if err != nil {
		return ProofBuiltRun{}, err
	}
	if stored.build.public == nil {
		return ProofBuiltRun{}, fmt.Errorf("uncalibrated proof build")
	}
	run := ProofBuiltRun{
		Release:           rel,
		Mode:              string(marker[:len(marker)-1]),
		Manifests:         manifests,
		CalibrationPolicy: storedCalibrationPolicy(stored.build),
		Public:            *stored.build.public,
		Entitled:          stored.build.entitled,
		Previous:          stored.build.manifest.Downstream.Previous,
		CaseFileSHA256:    stored.data.caseHash,
		MappedCasesSHA256: RecipeSHA256(stored.data.cases),
		CaseCounts:        stored.build.manifest.CaseCounts,
		Cases:             stored.data.cases,
		Controls:          stored.data.controls,
		Report:            stored.report,
		ReportRaw:         stored.raw,
		Sidecar:           stored.sidecar,
	}
	if run.Golden, err = frozen.read("trachuan/golden.csv", false); err != nil {
		return ProofBuiltRun{}, err
	}
	if mode := stored.build.manifest.ProofMode; mode != nil {
		run.ProofMode = *mode
	}
	parameters := stored.build.manifest.Recipe.Parameters
	if run.LexicalRuntime, err = validHistoricalLexicalRuntime(parameters["lexical_runtime"]); err != nil {
		return ProofBuiltRun{}, err
	}
	if run.RetrievalDraft, err = canonicalValue(parameters["retrieval_recipe"]); err != nil {
		return ProofBuiltRun{}, err
	}
	if run.RetrievalRecipe, err = canonicalValue(stored.build.manifest.RetrievalRecipe); err != nil {
		return ProofBuiltRun{}, err
	}
	if run.Recipes, err = manifestRecipes(manifests); err != nil {
		return ProofBuiltRun{}, err
	}
	if run.Artifacts, err = builtArtifacts(base, frozen.artifactState(), sizes); err != nil {
		return ProofBuiltRun{}, err
	}
	return run, nil
}

func readProofBuiltFiles(base string) ([]byte, map[string][]byte, error) {
	dir, err := ProofOpenCheckedDir(base)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, nil, hide("read release directory", err)
	}
	steps := append([]string{"snapshot"}, proofLaterSteps()...)
	expected := map[string]bool{".lock": true, runModeFile: true}
	for _, step := range steps {
		expected[step] = true
	}
	present := 0
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, nil, unsafePathError{fmt.Errorf("release entry is a symbolic link")}
		}
		if expected[entry.Name()] {
			present++
		}
	}
	if present != len(expected) || len(entries) != len(expected) {
		return nil, nil, fmt.Errorf("release does not hold exactly the sealed steps")
	}
	marker, err := proofReadPrivateAt(int(dir.Fd()), runModeFile, -1, maxProofMarkerBytes)
	if err != nil {
		return nil, nil, err
	}
	manifests := make(map[string][]byte, len(steps))
	for _, step := range steps {
		stepDir, openErr := ProofOpenCheckedDir(base, step)
		if openErr != nil {
			return nil, nil, openErr
		}
		manifests[step], err = proofReadPrivateAt(int(stepDir.Fd()), stepManifestBasename, -1, maxProofManifestBytes)
		_ = stepDir.Close()
		if err != nil {
			return nil, nil, err
		}
	}
	return marker, manifests, nil
}

func storedCalibrationPolicy(vb validatedBuild) ProofCalibrationPolicy {
	name, _ := vb.manifest.Recipe.Parameters["calibration"].(string)
	policy := ProofCalibrationPolicy{Name: name, PairVersion: 1, PublicEngineSHA256: vb.public.EngineRecipeSHA256}
	if vb.entitled != nil {
		policy.PairVersion = 2
		policy.EntitledEngineSHA256 = &vb.entitled.EngineRecipeSHA256
	}
	return policy
}

func manifestRecipes(manifests map[string][]byte) (map[string]json.RawMessage, error) {
	recipes := make(map[string]json.RawMessage, len(manifests))
	for step, raw := range manifests {
		fields, err := exactjson.Object(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid step manifest")
		}
		if recipes[step], err = exactjson.CanonicalJSON(fields["recipe"]); err != nil {
			return nil, fmt.Errorf("invalid step manifest")
		}
	}
	return recipes, nil
}

func builtArtifacts(base string, state *runState, sizes map[string]map[string]int64) (map[string]ProofArtifact, error) {
	artifacts := map[string]ProofArtifact{}
	for _, step := range []string{"build", "evaluate"} {
		captured, err := state.capture(base, step)
		if err != nil {
			return nil, err
		}
		for name, hash := range captured.manifest.Outputs {
			artifacts[step+"/"+name] = ProofArtifact{SHA256: hash, Size: sizes[step][name]}
		}
	}
	return artifacts, nil
}
