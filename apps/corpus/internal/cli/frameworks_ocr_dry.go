package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/pdftext"
)

func runFrameworkOCRDry(ctx context.Context, args []string, table parse.Table) error {
	flags := flag.NewFlagSet("ocr", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	pages := flags.String("max-pages", "", "")
	usd := flags.String("max-usd", "", "")
	dry := flags.Bool("dry-run", false, "")
	retry := flags.Bool("retry-failed", false, "")
	if err := flags.Parse(args[2:]); err != nil {
		return fmt.Errorf("parse OCR flags: %w", err)
	}
	if len(flags.Args()) != 0 {
		return errors.New("unexpected OCR arguments")
	}
	n, err := strconv.Atoi(*pages)
	if err != nil || n <= 0 {
		return errors.New("invalid max-pages")
	}
	if !regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,6})?$`).MatchString(*usd) {
		return errors.New("invalid max-usd")
	}
	parts := strings.SplitN(*usd, ".", 2)
	whole, parseErr := strconv.ParseInt(parts[0], 10, 64)
	if parseErr != nil || whole > 9_223_372_036_854 {
		return errors.New("invalid max-usd")
	}
	var fraction int64
	if len(parts) == 2 {
		fraction, parseErr = strconv.ParseInt(parts[1]+strings.Repeat("0", 6-len(parts[1])), 10, 64)
		if parseErr != nil || (whole == 9_223_372_036_854 && fraction > 775807) {
			return errors.New("invalid max-usd")
		}
	}
	maxUSD := whole*1_000_000 + fraction
	cfg, err := build.ConfigFromEnv()
	if err != nil {
		return fmt.Errorf("prepare OCR: %w", err)
	}
	prepared, err := build.PrepareConfig(cfg)
	if err != nil {
		return fmt.Errorf("prepare OCR: %w", err)
	}
	raw, err := os.ReadFile(prepared.RegistryPath)
	if err != nil {
		return fmt.Errorf("read registry: %w", err)
	}
	layout := func(ctx context.Context, data []byte) ([]string, error) {
		extractor, extractErr := pdftext.NewExtractor(ctx, pdftext.NewLimiter())
		if extractErr != nil {
			return nil, extractErr
		}
		doc, cancel := extractor.Open(ctx, data)
		defer cancel()
		return doc.Layout()
	}
	return executeFrameworkOCRWithLimits(ctx, prepared.SourceDir, prepared.WorkDir, args[0], args[1], raw, ocrcheck.CountPages, layout, *dry, &ocrcheck.PopplerRenderer{TempDir: prepared.TempDir}, n, maxUSD, *retry, table)
}

func executeFrameworkOCRDry(ctx context.Context, source, work, code, version string, raw []byte, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), table parse.Table) error {
	return executeFrameworkOCR(ctx, source, work, code, version, raw, count, layout, true, nil, table)
}

func executeFrameworkOCR(ctx context.Context, source, work, code, version string, raw []byte, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), dry bool, renderer ocr.VisionRenderer, table parse.Table) error {
	return executeFrameworkOCRWithLimits(ctx, source, work, code, version, raw, count, layout, dry, renderer, 1, 0, false, table)
}

func executeFrameworkOCRWithLimits(ctx context.Context, source, work, code, version string, raw []byte, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), dry bool, renderer ocr.VisionRenderer, maxPages int, maxUSD int64, retry bool, table parse.Table) error {
	reg, err := registry.ParseWithTable(bytes.NewReader(raw), table)
	if err != nil {
		return fmt.Errorf("parse registry: %w", err)
	}
	var selected *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			selected = f
			break
		}
	}
	if selected == nil || selected.OCR == nil {
		return errors.New("OCR edition unavailable")
	}
	cfg := selected.OCR
	if cfg.VisionTerms != "google-vision-2026-11-28" {
		return errors.New("unsupported OCR terms")
	}
	if _, ok := reg.OCRProviderTerms[cfg.VisionTerms]; !ok {
		return errors.New("missing OCR vision terms")
	}
	for _, checker := range cfg.Checkers {
		if _, ok := reg.OCRProviderTerms[checker.CheckerTerms]; !ok {
			return errors.New("missing OCR checker terms")
		}
	}
	file, err := selected.SelectedOCRSource(table)
	if err != nil {
		return fmt.Errorf("select OCR source: %w", err)
	}
	name, err := build.CheckedSourceFile(source, file.Path)
	if err != nil {
		return fmt.Errorf("check source: %w", err)
	}
	pdf, err := reg.ReadResolvedAt(source, file, name, table)
	if err != nil {
		return fmt.Errorf("read source: %w", err)
	}
	result, err := ocr.CheckEligibility(ctx, pdf, count, layout)
	if err != nil {
		return fmt.Errorf("check eligibility: %w", err)
	}
	if !result.Eligible {
		return fmt.Errorf("ineligible PDF: %s", result.Reason)
	}
	if dry {
		estimate, estimateErr := ocr.NewEstimate(selected.Code, selected.Version, file.SHA256, result.PageCount, table)
		if estimateErr != nil {
			return fmt.Errorf("create OCR estimate: %w", estimateErr)
		}
		return ocr.WriteEstimate(ctx, work, estimate, table)
	}
	cap, err := reg.OCRCapFor(selected.Code, selected.Version, file.SHA256, table)
	if err != nil {
		return fmt.Errorf("select OCR cap: %w", err)
	}
	images, err := ocr.RenderVisionPages(ctx, renderer, pdf, result.PageCount)
	if err != nil {
		return fmt.Errorf("render OCR pages: %w", err)
	}
	defer images.Close()
	return ocr.PrepareVision(ctx, work, reg, cap, cfg.VisionTerms, images, maxPages, maxUSD, retry)
}
