//go:build frameworksproof

package build

import (
	"context"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func proofLaterSteps() []string {
	return []string{"parse", "relate", "chunk", "embed", "build", "evaluate"}
}

func (o RunOptions) proofParserTable() (parse.Table, error) {
	table := o.ParserTable
	if table == nil {
		table = parse.Default()
	}
	table = table.Clone()
	return table, table.Validate()
}

func loadProofSteps(ctx context.Context, base string, options RunOptions, manifests map[string][]byte) (*snapshotParseInputs, map[string]map[string]int64, error) {
	snapshot, ok := manifests["snapshot"]
	if !ok {
		return nil, nil, fmt.Errorf("snapshot manifest missing")
	}
	frozen, err := loadCustodySnapshot(base, options.ParserTable, snapshot, false, options.OCRCapture)
	if err != nil {
		return nil, nil, err
	}
	validation := cloneSnapshotInputs(frozen)
	inputs, err := snapshotInputsFrozen(validation)
	if err != nil {
		return nil, nil, err
	}
	if err = validateExistingSnapshot(ctx, validation, stepRecipe("snapshot"), inputs, options); err != nil {
		return nil, nil, err
	}
	frozen.ocr = options.OCRCapture
	state := frozen.artifactState()
	state.parserTable = options.ParserTable
	if _, err = state.captureBytes(base, "snapshot", snapshot); err != nil {
		return nil, nil, err
	}
	sizes := map[string]map[string]int64{}
	for _, step := range proofLaterSteps() {
		raw, present := manifests[step]
		if !present {
			return nil, nil, fmt.Errorf("%s manifest missing", step)
		}
		if sizes[step], err = loadCustodyStep(base, step, state, raw); err != nil {
			return nil, nil, err
		}
	}
	parsed, err := state.capture(base, "parse")
	if err != nil {
		return nil, nil, err
	}
	if !steprecipe.ValidPair(frozen.manifest.Recipe.Version, parsed.manifest.Recipe.Version) {
		return nil, nil, fmt.Errorf("snapshot and parse recipes incompatible")
	}
	return frozen, sizes, nil
}

func checkProofSteps(ctx context.Context, base string, frozen *snapshotParseInputs, expectedBuild recipe) error {
	state := frozen.artifactState()
	for _, step := range proofLaterSteps() {
		inputs, err := stepInputs(base, step, &frozen.manifestHash, state)
		if err != nil {
			return err
		}
		captured, err := state.capture(base, step)
		if err != nil {
			return err
		}
		switch step {
		case "relate":
			err = validateExistingRelate(ctx, frozen, base, inputs)
		case "build":
			err = state.capturePublished(base, step, expectedBuild, inputs)
		case "evaluate":
			err = state.capturePublished(base, step, stepRecipe(step), inputs)
		default:
			err = state.capturePublished(base, step, captured.manifest.Recipe, inputs)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
