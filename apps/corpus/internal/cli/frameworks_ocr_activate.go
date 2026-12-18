package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func runFrameworkOCRActivate(ctx context.Context, args []string, out, errout io.Writer, table parse.Table) int {
	if len(args) != 2 {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr-activate <code> <version>")
		return 2
	}
	cfg, err := build.ConfigFromEnv()
	if err != nil {
		_, _ = fmt.Fprintln(errout, "OCR activation failed")
		return 1
	}
	prepared, err := build.PrepareConfig(cfg)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "OCR activation failed")
		return 1
	}
	raw, err := os.ReadFile(prepared.RegistryPath)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "OCR activation failed")
		return 1
	}
	reg, err := registry.ParseWithTable(bytes.NewReader(raw), table)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "OCR activation failed")
		return 1
	}
	return executeFrameworkOCRActivate(ctx, prepared.WorkDir, reg, args, os.Getenv("OPENAI_API_KEY"), out, errout, ocr.ActivateOpenAIEdition)
}

func executeFrameworkOCRActivate(ctx context.Context, work string, reg *registry.Registry, args []string, key string, out, errout io.Writer, activate func(context.Context, string, *registry.Registry, string, string, string) (ocr.OpenAIActivationResult, error)) int {
	result, err := activate(ctx, work, reg, args[0], args[1], key)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "OCR activation failed")
		return 1
	}
	_, _ = fmt.Fprintf(out, "model: %s\ndetail: %s\npixels: %d x %d\nimage token delta: %d\nsmall print: clean\nframing input tokens: %d\ntext added bytes: %d\ntext baseline input tokens: %d\ntext sample input tokens: %d\nactivation sha256: %s\n", result.Model, result.Detail, result.Width, result.Height, result.ImageTokenDelta, result.FramingInputTokens, result.TextAddedBytes, result.TextBaselineInputTokens, result.TextSampleInputTokens, result.SHA256)
	return 0
}
