package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/jackc/pgx/v5"

	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/frameworks/build"
	frameworkcommand "danny.vn/trachuan/internal/frameworks/command"
	frameworkexport "danny.vn/trachuan/internal/frameworks/export"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func newFrameworkBuildOptions(runtime build.PDFRuntime, table parse.Table) build.RunOptions {
	return newFrameworkBuildOptionsWithConfig(runtime, table, build.Config{}, "")
}

func newFrameworkBuildOptionsWithConfig(runtime build.PDFRuntime, table parse.Table, cfg build.Config, tempDir string) build.RunOptions {
	return build.RunOptions{ParserTable: table, PDFRuntime: runtime, OCRCapture: ocr.CaptureService{Renderer: popplerRendererFor(cfg, tempDir)}, OCRPageCounter: ocrcheck.CountPages}
}

func resolvedTempDir(work, explicit string) string {
	if explicit != "" {
		return explicit
	}
	if work == "" {
		return ""
	}
	checked, err := build.CheckedDirectory(filepath.Join(work, "tmp"))
	if err != nil || !strings.HasPrefix(checked, work+string(filepath.Separator)) {
		return ""
	}
	return checked
}

func runIDCommand(args []string) func(context.Context, []string, io.Writer, io.Writer, parse.Table, build.Config, error) int {
	if len(args) < 2 || args[0] != "ocr" {
		return nil
	}
	switch args[1] {
	case "agent-export":
		return runAgentExport
	case "correction-export":
		return runCorrectionExport
	case "acceptance":
		return runAcceptance
	}
	return nil
}

type frameworkBuildDeps struct {
	table       parse.Table
	config      build.Config
	configErr   error
	newEmbedder func() build.Embedder
	newDatabase func() build.Database
	calibration build.CalibrationOpener
	runBuild    func(context.Context, string, io.Writer, build.Embedder, build.Database, build.RunOptions, ...build.CalibrationOpener) error
	checkLinks  func(context.Context, io.Writer, build.RunOptions) error
	draftLinks  func(context.Context, string, io.Writer, io.Writer, build.RunOptions) error
	runExport   func(context.Context, frameworkexport.Request) error
	runLocal    func(context.Context, build.Config, []string, io.Writer, build.PDFExtractor, parse.Table, build.LocalOCRGate) error
}

func defaultFrameworkBuildDeps(table parse.Table) frameworkBuildDeps {
	cfg, cfgErr := build.ConfigFromEnv()
	return frameworkBuildDeps{
		table:       table,
		config:      cfg,
		configErr:   cfgErr,
		newEmbedder: func() build.Embedder { return newFrameworkEmbedderWithURL(cfg.EmbedderURL) },
		newDatabase: func() build.Database { return newFrameworkDatabaseWithConfig(table, cfg) },
		calibration: func(ctx context.Context, conn *pgx.Conn) (build.CalibrationEngine, func(), error) {
			return openFrameworkCalibration(ctx, conn, table, cfg.QueryEmbedderURL)
		},
		runBuild:   build.RunWithOptions,
		checkLinks: build.CheckLinks,
		draftLinks: build.DraftLinks,
		runExport:  frameworkexport.Export,
		runLocal:   frameworkcommand.RunWithLocalGate,
	}
}

func runFrameworks(ctx context.Context, args []string, out, errout io.Writer) int {
	return runFrameworksWithDeps(ctx, args, out, errout, defaultFrameworkBuildDeps(parse.Default()))
}

func runFrameworksWithDeps(ctx context.Context, args []string, out, errout io.Writer, deps frameworkBuildDeps) int {
	if IsFrameworksProof(args) {
		cfg, cfgErr := deps.edgeConfig()
		return runFrameworkProof(ctx, args, cfg, cfgErr)
	}
	if !isFrameworkEdition(args) && (len(args) == 0 || !isFrameworkCommand(args[0])) {
		_, _ = fmt.Fprintln(errout, frameworksUsage)
		return 2
	}
	isBuild := len(args) > 0 && args[0] == "build"
	if isBuild {
		_, _, _, err := parseFrameworkBuildFlags(args[1:])
		if err != nil {
			_, _ = fmt.Fprintln(errout, frameworksUsage)
			return 2
		}
	}
	isOCR := len(args) > 0 && (args[0] == "ocr" || args[0] == "ocr-activate")
	child, isChild := ctx.Value(frameworksChildKey{}).(frameworksChild)
	gate := child.gate
	if (isBuild || isOCR) && !isChild {
		return runFrameworkIsolated(ctx, args, out, errout)
	}
	cfg, cfgErr := deps.edgeConfig()
	childErrout := errout
	work := resolvedWorkRoot(cfg.WorkDir)
	if isChild {
		defer child.close()
	} else {
		gate = output.New(out, errout, false)
	}
	restoreLogger := gate.InstallLogger()
	defer func() {
		gate.Close()
		if isChild {
			_, _ = childErrout.Write(gate.Diagnostics())
		} else {
			_ = writeFrameworkDiagnostics(work, gate.Diagnostics())
		}
		restoreLogger()
	}()
	out, errout = gate.Stdout(), gate.Stderr()
	if isOCR && runIDCommand(args) == nil {
		gate.Classify(args[0] == "ocr")
	} else if !isOCR && !isBuild {
		gate.Classify(false)
	}
	if isOCR {
		if args[0] == "ocr-activate" {
			return runFrameworkOCRActivate(ctx, args[1:], out, errout, deps.table, cfg, cfgErr)
		}
		if run := runIDCommand(args); run != nil {
			status := run(ctx, args[2:], out, errout, deps.table, cfg, cfgErr)
			if status == 0 {
				gate.Classify(false)
			}
			return status
		}
		if len(args) > 1 && args[1] == "agent-import" {
			return runAgentImport(ctx, args[2:], out, errout, deps.table, cfg, cfgErr)
		}
		if len(args) > 1 && args[1] == "correction-import" {
			return runCorrectionImport(ctx, args[2:], out, errout, deps.table, cfg, cfgErr)
		}
		return runFrameworksOCR(ctx, args[1:], errout, deps.table, cfg, cfgErr)
	}
	if len(args) > 0 && args[0] == "export" {
		runExport := deps.runExport
		if runExport == nil {
			runExport = frameworkexport.Export
		}
		return runFrameworksExportWith(ctx, args[1:], errout, cfg, cfgErr, runExport)
	}
	runtime := build.NewLazyPDFRuntime(ctx)
	tempDir := resolvedTempDir(work, cfg.TempDir)
	localGate := func(ctx context.Context, reg *registry.Registry) (map[build.OCREditionKey]build.OCRGateDecision, error) {
		if cfgErr != nil {
			return nil, cfgErr
		}
		prepared, prepErr := build.PrepareConfig(cfg)
		if prepErr != nil {
			return nil, prepErr
		}
		service := ocr.CaptureService{Renderer: popplerRendererFor(prepared, prepared.TempDir)}
		return service.LocalGate(ctx, prepared, reg, ocrcheck.CountPages, runtime)
	}
	if len(args) == 1 && args[0] == "check-titles" || len(args) == 3 && args[0] == "import-titles" && args[1] == "--input" {
		err := cfgErr
		if err == nil {
			if args[0] == "check-titles" {
				err = build.CheckTitlesWithConfig(ctx, cfg, runtime, deps.table, localGate)
			} else {
				err = build.ImportTitlesWithConfig(ctx, cfg, args[2], runtime, deps.table, localGate)
			}
		}
		if err != nil {
			_, _ = fmt.Fprintln(errout, "frameworks titles command failed")
			return 1
		}
		return 0
	}
	if len(args) == 2 && args[0] == "release-row" {
		return runFrameworksReleaseRow(ctx, args[1], errout, cfg, cfgErr)
	}
	if len(args) > 0 && args[0] == "check-links" {
		opts := newFrameworkBuildOptionsWithConfig(runtime, deps.table, cfg, tempDir)
		opts.Config = cfg
		return runFrameworksCheckLinksWith(ctx, args[1:], out, errout, opts, func(ctx context.Context, out io.Writer, options build.RunOptions) error {
			if cfgErr != nil {
				gate.RecordError(cfgErr)
				return cfgErr
			}
			err := deps.checkLinks(ctx, out, options)
			if err != nil && !errors.Is(err, build.ErrLinksStale) {
				gate.RecordError(err)
			}
			return err
		})
	}
	if len(args) > 0 && args[0] == "draft-links" {
		opts := newFrameworkBuildOptionsWithConfig(runtime, deps.table, cfg, tempDir)
		opts.Config = cfg
		return runFrameworksDraftLinksWith(ctx, args[1:], out, errout, opts, func(ctx context.Context, path string, out, errOut io.Writer, options build.RunOptions) error {
			if cfgErr != nil {
				gate.RecordError(cfgErr)
				return cfgErr
			}
			err := deps.draftLinks(ctx, path, out, errOut, options)
			if err != nil && !errors.Is(err, build.ErrDraftLinksFailed) {
				gate.RecordError(err)
			}
			return err
		})
	}
	if len(args) == 1 && args[0] == "edges" || isFrameworkEdition(args) {
		if cfgErr != nil {
			_, _ = fmt.Fprintln(errout, cfgErr)
			return 1
		}
		if err := deps.runLocal(ctx, cfg, args, out, runtime, deps.table, localGate); err != nil {
			if diagnostic, ok := err.(interface{ PrivateDiagnostic() string }); ok {
				_ = writeFrameworkDiagnostics(work, []byte(diagnostic.PrivateDiagnostic()+"\n"))
			}
			_, _ = fmt.Fprintln(errout, err)
			return 1
		}
		return 0
	}
	if len(args) == 0 || args[0] != "build" {
		_, _ = fmt.Fprintln(errout, frameworksUsage)
		return 2
	}
	opts := newFrameworkBuildOptionsWithConfig(runtime, deps.table, cfg, tempDir)
	opts.Config = cfg
	return runFrameworksBuildWith(ctx, args[1:], out, errout, opts, func(ctx context.Context, rel string, options build.RunOptions) error {
		if cfgErr != nil {
			gate.RecordError(cfgErr)
			return cfgErr
		}
		err := deps.runBuild(ctx, rel, out, deps.newEmbedder(), deps.newDatabase(), options, deps.calibration)
		if err != nil {
			gate.RecordError(err)
		}
		return err
	})
}

const frameworksUsage = "usage: corpus frameworks build <rel> [--trial-retrieval-4] [--law-release '<cc>/<rel>=<dir>'] | check-links [--law-release '<cc>/<rel>=<dir>'] | draft-links [--law-release '<cc>/<rel>=<dir>'] <drafts.yaml> | export <rel> --signed-release <dir> --out <dir> | release-row <rel> | import-titles --input <file> | check-titles"

func parseFrameworkLawReleaseFlags(args []string, allowPositional bool) (string, []string, error) {
	return parseFrameworkFlags(args, allowPositional, nil)
}

func parseFrameworkFlags(args []string, allowPositional bool, trial *bool) (string, []string, error) {
	var positional string
	var raw []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--trial-retrieval-4" && trial != nil && !*trial:
			*trial = true
		case arg == "--law-release":
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("missing value for --law-release")
			}
			i++
			raw = append(raw, args[i])
		case strings.HasPrefix(arg, "--law-release="):
			raw = append(raw, strings.TrimPrefix(arg, "--law-release="))
		case strings.HasPrefix(arg, "-"):
			return "", nil, fmt.Errorf("unknown flag %q", arg)
		default:
			if !allowPositional || positional != "" {
				return "", nil, fmt.Errorf("unexpected argument %q", arg)
			}
			positional = arg
		}
	}
	if allowPositional && positional == "" {
		return "", nil, fmt.Errorf("missing required argument")
	}
	return positional, raw, nil
}

func parseFrameworkBuildFlags(args []string) (string, []string, bool, error) {
	var trial bool
	rel, raw, err := parseFrameworkFlags(args, true, &trial)
	if err != nil {
		return "", nil, false, err
	}
	if !releaseverify.ValidFrameworksRelease(rel) {
		return "", nil, false, fmt.Errorf("invalid frameworks release")
	}
	return rel, raw, trial, nil
}

func parseFrameworkLawReleaseArgs(args []string, allowPositional bool) (string, []lawinput.Selection, bool, error) {
	positional, raw, err := parseFrameworkLawReleaseFlags(args, allowPositional)
	if err != nil {
		return "", nil, true, err
	}
	selections, err := lawinput.ParseSelections(raw)
	if err != nil {
		return "", nil, false, err
	}
	return positional, selections, false, nil
}

func parseFrameworkCheckLinksArgs(args []string) ([]lawinput.Selection, bool, error) {
	_, selections, usageErr, err := parseFrameworkLawReleaseArgs(args, false)
	return selections, usageErr, err
}

func parseFrameworkDraftLinksArgs(args []string) (string, []lawinput.Selection, bool, error) {
	return parseFrameworkLawReleaseArgs(args, true)
}

func runFrameworksDraftLinksWith(ctx context.Context, args []string, out, errout io.Writer, options build.RunOptions, runDraft func(context.Context, string, io.Writer, io.Writer, build.RunOptions) error) int {
	draftsPath, selections, usageErr, err := parseFrameworkDraftLinksArgs(args)
	if usageErr {
		_, _ = fmt.Fprintln(errout, frameworksUsage)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 2
	}
	options.LawReleases = selections
	if err = runDraft(ctx, draftsPath, out, errout, options); err != nil {
		if errors.Is(err, build.ErrDraftLinksFailed) {
			return 1
		}
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}

func runFrameworksCheckLinksWith(ctx context.Context, args []string, out, errout io.Writer, options build.RunOptions, runCheck func(context.Context, io.Writer, build.RunOptions) error) int {
	selections, usageErr, err := parseFrameworkCheckLinksArgs(args)
	if usageErr {
		_, _ = fmt.Fprintln(errout, frameworksUsage)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 2
	}
	options.LawReleases = selections
	if err := runCheck(ctx, out, options); err != nil {
		if errors.Is(err, build.ErrLinksStale) {
			return 1
		}
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}

func runFrameworksBuildWith(ctx context.Context, args []string, _ io.Writer, errout io.Writer, options build.RunOptions, runBuild func(context.Context, string, build.RunOptions) error) int {
	rel, raw, trial, err := parseFrameworkBuildFlags(args)
	if err != nil {
		_, _ = fmt.Fprintln(errout, frameworksUsage)
		return 2
	}
	selections, err := lawinput.ParseSelections(raw)
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 2
	}
	options.LawReleases = selections
	options.TrialRetrieval4 = trial
	if err := runBuild(ctx, rel, options); err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}
