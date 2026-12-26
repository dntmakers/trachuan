package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type stepPlan struct {
	options      RunOptions
	target       string
	exists       bool
	inputs       map[string]*string
	parseInputs  *snapshotParseInputs
	recipe       recipe
	registryData []byte
	pair         recipePair
	pdfIdentity  string
	pdfRequired  bool
}

func prepareStep(ctx context.Context, base, step string, embedder Embedder, options RunOptions) (stepPlan, error) {
	options.ParserTable = options.ParserTable.Clone()
	if err := options.ParserTable.Validate(); err != nil {
		return stepPlan{}, err
	}
	if options.state == nil {
		options.state = &runState{}
	}
	options.state.parserTable = options.ParserTable
	target, err := checkedDir(filepath.Join(base, step))
	if err != nil {
		return stepPlan{}, err
	}
	if !contained(target, base) {
		return stepPlan{}, unsafePathError{fmt.Errorf("step directory outside release directory")}
	}
	info, err := os.Lstat(target)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return stepPlan{}, hide("inspect step", err)
	}
	if exists && !info.IsDir() {
		return stepPlan{}, unsafePathError{fmt.Errorf("invalid step directory")}
	}
	if options.state.legacy && !exists {
		return stepPlan{}, fmt.Errorf("run mode missing, use a new release")
	}
	err = nil
	var inputs map[string]*string
	var parseInputs *snapshotParseInputs
	if step == "snapshot" && exists {
		parseInputs, err = readSnapshotParseInputs(base, options.ParserTable)
		if err == nil {
			inputs, err = snapshotInputsFrozen(parseInputs)
		}
	} else if step != "snapshot" {
		if options.state != nil && options.state.snapshotManifest != nil {
			parseInputs, err = readSnapshotWithManifest(base, options.ParserTable, options.state.snapshotManifest)
		} else {
			parseInputs, err = readSnapshotParseInputs(base, options.ParserTable)
		}
		if err == nil && step == "parse" {
			err = parseInputs.loadParseInputs()
		}
		if err == nil {
			err = verifyReadSnapshot(parseInputs, options.OCRCapture)
		}
		if err == nil {
			inputs, err = stepInputs(base, step, &parseInputs.manifestHash, options.state)
		}
	}
	if err != nil {
		return stepPlan{}, err
	}
	if parseInputs != nil {
		mode, bound := parseInputs.outputs[runModeFile]
		if bound != (options.runMode() != ordinaryMode) || bound && mode != digest([]byte(options.runMode())) {
			return stepPlan{}, fmt.Errorf("snapshot run mode mismatch")
		}
		parseInputs.state = options.state
		parseInputs.ocr = options.OCRCapture
		parseInputs.projectDownstream = options.projectDownstream
		parseInputs.inspectRestored = options.inspectRestored
	}
	sealedExtractorVersion, sealedParse := "", 0
	if parseInputs != nil && step != "snapshot" && (step != "parse" || exists) {
		frozenParse, captureErr := options.state.capture(base, "parse")
		if captureErr != nil {
			return stepPlan{}, captureErr
		}
		if !steprecipe.ValidPair(parseInputs.manifest.Recipe.Version, frozenParse.manifest.Recipe.Version) {
			return stepPlan{}, fmt.Errorf("inputs or recipe changed")
		}
		sealedParse = frozenParse.manifest.Recipe.Version
		sealedExtractorVersion, _ = frozenParse.manifest.Recipe.Parameters["pdf_extractor_version"].(string)
	}
	r := stepRecipe(step)
	if step == "build" {
		r, err = options.runBuildRecipe(base, parseInputs, exists)
		if err != nil {
			return stepPlan{}, err
		}
	}
	var registryData []byte
	if step == "snapshot" && !exists {
		if registryData, err = readFile(options.Config.RegistryPath); err != nil {
			return stepPlan{}, err
		}
	}
	pair, err := runRecipePair(options.recipePair, step, exists, parseInputs, &r)
	if err != nil {
		return stepPlan{}, err
	}
	pdfIdentity := ""
	pdfRequired := false
	if step == "parse" {
		reg := parseInputs.registry
		needsPDF := false
		for _, v := range releaseVersions(reg) {
			pdf := options.ParserTable.NeedsPDF(v.Parser)
			needsPDF = needsPDF || pdf
		}
		if needsPDF && availablePDFRuntime(options.PDFRuntime) {
			pdfIdentity = options.PDFRuntime.RuntimeIdentity()
			if pdfIdentity == "" {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return stepPlan{}, ctxErr
				}
				return stepPlan{}, fmt.Errorf("PDF runtime configuration error")
			}
		}
		r, err = pdfParseRecipe(reg, pdfIdentity, options.ParserTable)
		if err != nil {
			return stepPlan{}, err
		}
		version := sealedParse
		if version == 0 {
			version = parseVersionFor(pair, parseInputs.manifest.Recipe.Version)
		}
		parseInputs.parseVersion = version
		if steprecipe.OCRGate(version) != 0 {
			r, err = parseRecipeOCR(r, options.ParserTable, version)
			if err != nil {
				return stepPlan{}, err
			}
		}
		if options.validateReleaseRecipe {
			raw, marshalErr := json.Marshal(r)
			if _, decodeErr := steprecipe.DecodeStep("parse", raw, options.ParserTable); marshalErr != nil || decodeErr != nil {
				return stepPlan{}, fmt.Errorf("invalid parse recipe")
			}
		}
		_, pdfRequired = r.Parameters["pdf_runtime_sha256"]
		if exists && !pdfRequired {
			r.Parameters["pdf_extractor_version"] = sealedExtractorVersion
		}
		if pdfRequired {
			if verifyErr := options.PDFRuntime.VerifyRuntime(ctx); verifyErr != nil || options.PDFRuntime.RuntimeIdentity() != pdfIdentity {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return stepPlan{}, ctxErr
				}
				return stepPlan{}, fmt.Errorf("PDF runtime verification failed")
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return stepPlan{}, ctxErr
			}
		}
	}
	if step == "embed" {
		if embedder == nil {
			return stepPlan{}, fmt.Errorf("embedder unavailable")
		}
		if embedder.Recipe() != r.Parameters["law_stage_recipe_hash"] {
			return stepPlan{}, fmt.Errorf("embed: inputs or recipe changed")
		}
	}
	return stepPlan{options: options, target: target, exists: exists, inputs: inputs, parseInputs: parseInputs, recipe: r, registryData: registryData, pair: pair, pdfIdentity: pdfIdentity, pdfRequired: pdfRequired}, nil
}
