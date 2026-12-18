package build

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/parse"
	"golang.org/x/sys/unix"
)

type runState struct {
	legacy           bool
	parserTable      parse.Table
	snapshotManifest []byte
	steps            map[string]*frozenStep
}

type RunOptions struct {
	Config                Config
	TrialRetrieval4       bool
	snapshotOnly          bool
	modeOverride          string
	classifyFailure       func(string, error) error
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
	syncRunDir            func(string) error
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
	cfg, err := prepareConfig(options.Config)
	if err != nil {
		return err
	}
	options.Config = cfg
	work := cfg.WorkDir
	if err = CheckReleaseEntry(work, rel); err != nil {
		return err
	}
	base, err := checkedDir(filepath.Join(work, rel))
	if err != nil {
		return err
	}
	if !contained(base, work) {
		return unsafePathError{fmt.Errorf("release directory outside work directory")}
	}
	base, lock, err := OpenRelease(work, rel, true)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return options.lockFailure(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return hide("read release directory", err)
	}
	options.state = &runState{parserTable: options.ParserTable}
	if options.snapshotOnly && len(entries) != 1 {
		return fmt.Errorf("snapshot requires a fresh release")
	}
	if err = options.bindRunMode(base, entries); err != nil {
		return err
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return hide("create run id", err)
	}
	options.validateReleaseRecipe = true
	request := DatabaseRequest{WorkDir: work, TempDir: cfg.TempDir, Rel: rel, RunID: fmt.Sprintf("%x", id)}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
		if err = ctx.Err(); err != nil {
			return fmt.Errorf("%s: %w", step, err)
		}
		if !options.state.legacy {
			if err = options.checkRunMode(base); err != nil {
				return fmt.Errorf("%s: %w", step, err)
			}
		}
		if err = runStep(ctx, base, step, request, cfg.SourceDir, out, embedder, database, options, calibration...); err != nil {
			return options.stepFailure(step, err)
		}
		if step == "snapshot" && options.snapshotOnly {
			return nil
		}
		if step == "build" && options.state.legacy {
			if err = options.publishRunMode(base, entries); err != nil {
				return err
			}
			options.state.legacy = false
		}
	}
	return nil
}
func runStep(ctx context.Context, base, step string, request DatabaseRequest, source string, out io.Writer, embedder Embedder, database Database, options RunOptions, calibration ...CalibrationOpener) error {
	if options.Config.SourceDir == "" || !filepath.IsAbs(options.Config.SourceDir) {
		return fmt.Errorf("source directory is required")
	}
	if options.Config.WorkDir == "" || !filepath.IsAbs(options.Config.WorkDir) {
		return fmt.Errorf("work directory is required")
	}
	if options.Config.RegistryPath == "" || !filepath.IsAbs(options.Config.RegistryPath) {
		return fmt.Errorf("registry path is required")
	}
	if options.Config.TempDir == "" || !filepath.IsAbs(options.Config.TempDir) {
		return fmt.Errorf("temporary directory is required")
	}
	plan, err := prepareStep(ctx, base, step, embedder, options)
	if err != nil {
		return err
	}
	if plan.exists {
		return verifyPreparedStep(ctx, base, step, request, out, embedder, plan)
	}
	options, target, inputs, parseInputs, r := plan.options, plan.target, plan.inputs, plan.parseInputs, plan.recipe
	registryData, pair, pdfIdentity, pdfRequired := plan.registryData, plan.pair, plan.pdfIdentity, plan.pdfRequired

	tmp, err := checkedDir(filepath.Join(base, ".tmp-"+step+"-"+request.RunID))
	if err != nil {
		return err
	}
	if !contained(tmp, base) {
		return unsafePathError{fmt.Errorf("temporary directory outside release directory")}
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
		inputs, err = snapshotForRun(ctx, base, tmp, request, options, stage, pair, registryData)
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
