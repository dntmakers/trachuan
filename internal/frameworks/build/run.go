package build

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"golang.org/x/sys/unix"
)

type runState struct {
	legacy           bool
	parserTable      parse.Table
	snapshotManifest []byte
	steps            map[string]*frozenStep
}

type RunOptions struct {
	TrialRetrieval4       bool
	state                 *runState
	PDFRuntime            PDFRuntime
	OCRCapture            OCRCapture
	OCRPageCounter        func(context.Context, []byte) (int, error)
	recipePair            recipePair
	ParserTable           parse.Table
	validateReleaseRecipe bool
	verifyPredecessor     predecessorVerifier
	skipPredecessor       bool
	LawReleases           []lawinput.Selection
	law                   lawRunOptions
	projectDownstream     downstreamProjector
	inspectRestored       restoredInspector
	removeScratch         func(string) error
}

func RunWithOptions(ctx context.Context, rel string, out io.Writer, embedder Embedder, database Database, options RunOptions, calibration ...CalibrationOpener) error {
	options.ParserTable = options.ParserTable.Clone()
	if err := options.ParserTable.Validate(); err != nil {
		return err
	}
	if len(calibration) > 1 {
		return fmt.Errorf("multiple calibration engine openers")
	}
	if !regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`).MatchString(rel) {
		return fmt.Errorf("invalid release id")
	}
	source, work, err := prepare()
	if err != nil {
		return err
	}
	base, err := checkedDir(filepath.Join(work, rel))
	if err != nil {
		return err
	}
	if !contained(base, work) {
		return fmt.Errorf("release directory outside work directory")
	}
	if err = makeDirectory(base); err != nil {
		return err
	}
	fd, err := unix.Open(filepath.Join(base, ".lock"), unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return hide("open release lock", err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return hide("release locked", err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return hide("read release directory", err)
	}
	options.state = &runState{parserTable: options.ParserTable}
	if err = options.bindRunMode(base, entries); err != nil {
		return err
	}
	if !options.state.legacy {
		if err = removeRunTemps(base, entries); err != nil {
			return err
		}
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return hide("create run id", err)
	}
	options.validateReleaseRecipe = true
	request := DatabaseRequest{WorkDir: work, Rel: rel, RunID: fmt.Sprintf("%x", id)}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
		if err = ctx.Err(); err != nil {
			return fmt.Errorf("%s: %w", step, err)
		}
		if !options.state.legacy {
			if err = options.checkRunMode(base); err != nil {
				return fmt.Errorf("%s: %w", step, err)
			}
		}
		if err = runStep(ctx, base, step, request, source, out, embedder, database, options, calibration...); err != nil {
			return fmt.Errorf("%s: %w", step, err)
		}
		if step == "build" && options.state.legacy {
			if err = options.writeRunMode(base); err != nil {
				return err
			}
			options.state.legacy = false
			if err = removeRunTemps(base, entries); err != nil {
				return err
			}
		}
	}
	return nil
}
func runStep(ctx context.Context, base, step string, request DatabaseRequest, source string, out io.Writer, embedder Embedder, database Database, options RunOptions, calibration ...CalibrationOpener) error {
	options.ParserTable = options.ParserTable.Clone()
	if err := options.ParserTable.Validate(); err != nil {
		return err
	}
	if options.state == nil {
		options.state = &runState{}
	}
	options.state.parserTable = options.ParserTable
	target, err := checkedDir(filepath.Join(base, step))
	if err != nil {
		return err
	}
	if !contained(target, base) {
		return fmt.Errorf("step directory outside release directory")
	}
	info, err := os.Lstat(target)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return hide("inspect step", err)
	}
	if exists && !info.IsDir() {
		return fmt.Errorf("invalid step directory")
	}
	if options.state.legacy && !exists {
		return fmt.Errorf("run mode missing, use a new release")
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
		return err
	}
	if parseInputs != nil {
		mode, bound := parseInputs.outputs[runModeFile]
		if bound != options.TrialRetrieval4 || bound && mode != digest([]byte(trialMode)) {
			return fmt.Errorf("snapshot run mode mismatch")
		}
		parseInputs.state = options.state
		parseInputs.ocr = options.OCRCapture
		parseInputs.projectDownstream = options.projectDownstream
		parseInputs.inspectRestored = options.inspectRestored
	}
	sealedExtractorVersion := ""
	if parseInputs != nil && step != "snapshot" && (step != "parse" || exists) {
		frozenParse, captureErr := options.state.capture(base, "parse")
		if captureErr != nil {
			return captureErr
		}
		if !steprecipe.ValidPair(parseInputs.manifest.Recipe.Version, frozenParse.manifest.Recipe.Version) {
			return fmt.Errorf("inputs or recipe changed")
		}
		sealedExtractorVersion, _ = frozenParse.manifest.Recipe.Parameters["pdf_extractor_version"].(string)
	}
	r := stepRecipe(step)
	if step == "build" {
		r, err = options.runBuildRecipe(base, parseInputs, exists)
		if err != nil {
			return err
		}
	}
	var registryData []byte
	if step == "snapshot" && !exists {
		if registryData, err = readFile("sources/frameworks.yaml"); err != nil {
			return err
		}
	}
	pair, err := runRecipePair(options.recipePair, step, exists, parseInputs, &r)
	if err != nil {
		return err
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
					return ctxErr
				}
				return fmt.Errorf("PDF runtime configuration error")
			}
		}
		r, err = pdfParseRecipe(reg, pdfIdentity, options.ParserTable)
		if err != nil {
			return err
		}
		if selection := steprecipe.OCRSelection(parseInputs.manifest.Recipe.Version); selection != 0 {
			r, err = parseRecipeOCR(r, options.ParserTable, selection)
			if err != nil {
				return err
			}
		}
		if options.validateReleaseRecipe {
			raw, marshalErr := json.Marshal(r)
			if _, decodeErr := steprecipe.DecodeStep("parse", raw, options.ParserTable); marshalErr != nil || decodeErr != nil {
				return fmt.Errorf("invalid parse recipe")
			}
		}
		_, pdfRequired = r.Parameters["pdf_runtime_sha256"]
		if exists && !pdfRequired {
			r.Parameters["pdf_extractor_version"] = sealedExtractorVersion
		}
		if pdfRequired {
			if verifyErr := options.PDFRuntime.VerifyRuntime(ctx); verifyErr != nil || options.PDFRuntime.RuntimeIdentity() != pdfIdentity {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				return fmt.Errorf("PDF runtime verification failed")
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
		}
	}
	if step == "embed" {
		if embedder == nil {
			return fmt.Errorf("embedder unavailable")
		}
		if embedder.Recipe() != r.Parameters["law_stage_recipe_hash"] {
			return fmt.Errorf("embed: inputs or recipe changed")
		}
	}
	if exists {
		switch step {
		case "snapshot":
			err = validateExistingSnapshot(ctx, parseInputs, r, inputs, options)
		case "relate":
			err = validateExistingRelate(ctx, parseInputs, base, inputs)
		default:
			err = options.state.validateStep(base, step, r, inputs)
		}
		if err != nil {
			return err
		}
		if step == "snapshot" && options.state != nil {
			classifyOutput(out, parseInputs.registry)
			options.state.snapshotManifest = append([]byte(nil), parseInputs.manifestData...)
			if _, captureErr := options.state.captureBytes(base, step, parseInputs.manifestData); captureErr != nil {
				return captureErr
			}
		}
		if step == "embed" {
			if err = validateEmbeddings(ctx, base, target, embedder, *inputs["chunk/manifest.json"], false, parseInputs); err != nil {
				return err
			}
		}
		if step == "build" {
			if err = validateBuild(base, parseInputs, r); err != nil {
				return err
			}
		}
		if step == "evaluate" {
			if err = validateStoredEvaluation(ctx, base, request.Rel, parseInputs); err != nil {
				return err
			}
		}
		if _, err = fmt.Fprintf(out, "%s skipped\n", step); err != nil {
			return hide("write progress", err)
		}
		return nil
	}
	tmp, err := checkedDir(filepath.Join(base, ".tmp-"+step+"-"+request.RunID))
	if err != nil {
		return err
	}
	if !contained(tmp, base) {
		return fmt.Errorf("temporary directory outside release directory")
	}
	if err = os.Mkdir(tmp, 0700); err != nil {
		return hide("create step directory", err)
	}
	stage := newStagedOutputs(tmp)
	if parseInputs != nil {
		parseInputs.stage = stage
	}
	var opener CalibrationOpener
	if len(calibration) > 0 {
		opener = calibration[0]
	}

	switch step {
	case "snapshot":
		inputs, err = snapshotForRun(ctx, base, tmp, source, request, options, stage, pair, registryData)
	case "parse":
		err = parseStepWith(ctx, base, tmp, options.PDFRuntime, parseInputs)
	case "relate":
		err = relateStep(ctx, base, tmp, parseInputs)
	case "chunk":
		err = chunkStep(ctx, base, tmp, parseInputs)
	case "embed":
		err = embedStep(ctx, base, tmp, embedder, parseInputs)
	case "build":
		err = buildStep(ctx, base, tmp, request, r, embedder, database, opener, parseInputs)
	case "evaluate":
		err = evaluateStep(ctx, base, tmp, request, database, parseInputs)
	}
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if pdfRequired {
		if verifyErr := options.PDFRuntime.VerifyRuntime(ctx); verifyErr != nil || options.PDFRuntime.RuntimeIdentity() != pdfIdentity {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return fmt.Errorf("PDF runtime verification failed")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if step == "embed" {
		if err := validateEmbeddings(ctx, base, tmp, embedder, *inputs["chunk/manifest.json"], true, parseInputs); err != nil {
			return err
		}
	}
	if err := seal(tmp, target, r, inputs, stage); err != nil {
		return err
	}
	if step == "snapshot" {
		frozen, readErr := readSnapshotWithManifest(base, options.ParserTable, stage.manifest)
		if readErr != nil {
			return readErr
		}
		classifyOutput(out, frozen.registry)
		options.state.snapshotManifest = append([]byte(nil), frozen.manifestData...)
		if _, captureErr := options.state.captureBytes(base, step, frozen.manifestData); captureErr != nil {
			return captureErr
		}
		if captureErr := options.state.capturePublished(base, step, r, inputs); captureErr != nil {
			return captureErr
		}
	} else {
		if _, captureErr := options.state.captureBytes(base, step, stage.manifest); captureErr != nil {
			return captureErr
		}
		if captureErr := options.state.capturePublished(base, step, r, inputs); captureErr != nil {
			return captureErr
		}
	}
	if _, err := fmt.Fprintf(out, "%s complete\n", step); err != nil {
		return hide("write progress", err)
	}
	return nil
}
