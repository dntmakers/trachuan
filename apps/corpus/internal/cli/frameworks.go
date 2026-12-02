package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/frameworks/build"
	frameworkcommand "danny.vn/trachuan/internal/frameworks/command"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func newFrameworkBuildOptions(runtime build.PDFRuntime) build.RunOptions {
	return build.RunOptions{PDFRuntime: runtime, OCRCapture: ocr.CaptureService{Renderer: &ocrcheck.PopplerRenderer{}}, OCRPageCounter: ocrcheck.CountPages}
}

func runIDCommand(args []string) func(context.Context, []string, io.Writer, io.Writer) int {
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

func runFrameworks(ctx context.Context, args []string, out, errout io.Writer) int {
	isBuild := len(args) > 0 && args[0] == "build"
	isOCR := len(args) > 0 && (args[0] == "ocr" || args[0] == "ocr-activate")
	child, isChild := ctx.Value(frameworksChildKey{}).(frameworksChild)
	gate := child.gate
	if (isBuild || isOCR) && !isChild {
		return runFrameworkIsolated(ctx, args, out, errout)
	}
	childErrout := errout
	work := resolvedWorkRoot(os.Getenv("FRAMEWORKS_WORK_DIR"))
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
			return runFrameworkOCRActivate(ctx, args[1:], out, errout)
		}
		if run := runIDCommand(args); run != nil {
			status := run(ctx, args[2:], out, errout)
			if status == 0 {
				gate.Classify(false)
			}
			return status
		}
		if len(args) > 1 && args[1] == "agent-import" {
			return runAgentImport(ctx, args[2:], out, errout)
		}
		if len(args) > 1 && args[1] == "correction-import" {
			return runCorrectionImport(ctx, args[2:], out, errout)
		}
		return runFrameworksOCR(ctx, args[1:], errout)
	}
	runtime := build.NewLazyPDFRuntime(ctx)
	localGate := func(ctx context.Context, reg *registry.Registry) (map[build.OCREditionKey]build.OCRGateDecision, error) {
		service := ocr.CaptureService{Renderer: &ocrcheck.PopplerRenderer{}}
		return service.LocalGate(ctx, reg, ocrcheck.CountPages, runtime)
	}
	if len(args) == 1 && args[0] == "check-titles" || len(args) == 3 && args[0] == "import-titles" && args[1] == "--input" {
		var err error
		if args[0] == "check-titles" {
			err = build.CheckTitlesWithLocalGate(ctx, runtime, nil, localGate)
		} else {
			err = build.ImportTitlesWithLocalGate(ctx, args[2], runtime, nil, localGate)
		}
		if err != nil {
			_, _ = fmt.Fprintln(errout, "frameworks titles command failed")
			return 1
		}
		return 0
	}
	if len(args) == 2 && args[0] == "release-row" {
		return runFrameworksReleaseRow(ctx, args[1], errout)
	}
	if len(args) == 1 && args[0] == "edges" || len(args) == 2 && args[0] != "build" && args[0] != "release-row" && args[0] != "embed" {
		if err := frameworkcommand.RunWithLocalGate(ctx, args, out, runtime, nil, localGate); err != nil {
			if diagnostic, ok := err.(interface{ PrivateDiagnostic() string }); ok {
				_ = writeFrameworkDiagnostics(work, []byte(diagnostic.PrivateDiagnostic()+"\n"))
			}
			_, _ = fmt.Fprintln(errout, err)
			return 1
		}
		return 0
	}
	if len(args) != 2 || args[0] != "build" {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks build <rel> | release-row <rel> | import-titles --input <file> | check-titles")
		return 2
	}
	options := newFrameworkBuildOptions(runtime)
	if err := build.RunWithOptions(ctx, args[1], out, newFrameworkEmbedder(), newFrameworkDatabase(), options, openFrameworkCalibration); err != nil {
		gate.RecordError(err)
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}
