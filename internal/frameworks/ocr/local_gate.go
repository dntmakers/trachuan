package ocr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func (s CaptureService) LocalGate(ctx context.Context, reg *registry.Registry, count func(context.Context, []byte) (int, error), extractor build.PDFExtractor) (map[EditionKey]GateDecision, error) {
	source, work, err := build.PrepareSafety()
	if err != nil {
		return nil, err
	}
	home, err := accountHome()
	if err != nil {
		return nil, err
	}
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	waiver, err := readLocalWaivers(source)
	if err != nil {
		return nil, err
	}
	read := func(file registry.File) ([]byte, error) { return reg.ReadAt(source, file.Path) }
	layout := func(ctx context.Context, data []byte) ([]string, error) {
		if extractor == nil {
			return nil, errors.New("OCR eligibility runtime missing")
		}
		input, e := extractor.Extract(ctx, data, true, false)
		return input.Layout, e
	}
	return localGateParsed(ctx, managed, work, reg, waiver, read, count, layout, s.Renderer, nil)
}

func readLocalWaivers(source string) ([]byte, error) {
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return nil, err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	name, err := build.CheckedSourceFile(source, "trachuan/ocr-waivers.yaml")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	waiver, err := build.ReadOCRWaiver(root, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return waiver, err
}

func localGateParsed(ctx context.Context, managed, work string, reg *registry.Registry, waiverBytes []byte, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer, clock func() time.Time) (decisions map[EditionKey]GateDecision, resultErr error) {
	var waivers *waiverFile
	if waiverBytes != nil {
		var err error
		waivers, err = parseWaivers(waiverBytes, reg)
		if err != nil {
			return nil, fmt.Errorf("parse OCR waivers: %w", err)
		}
	}
	if clock == nil {
		clock = time.Now
	}
	l, err := openLedgerState(ctx, managed, work, clock, true)
	if err != nil && !errors.Is(err, errOCRNotInitialized) {
		return nil, fmt.Errorf("open OCR ledger: %w", err)
	}
	if l != nil {
		defer func() {
			if e := l.Close(); e != nil {
				decisions = nil
				resultErr = errors.Join(resultErr, e)
			}
		}()
	}
	rows, err := captureSelectionWith(ctx, nil, l, true, reg, read, count, layout, renderer, selectionPolicy{version: 2, waivers: waivers})
	if err != nil {
		return nil, err
	}
	decisions = make(map[EditionKey]GateDecision, len(rows))
	for _, row := range rows {
		key := EditionKey{Code: row.Code, Version: row.Version}
		decisions[key] = GateDecision{}
		if row.correction != nil {
			decisions[key] = row.correction.choice.decision
			continue
		}
		if row.Checker.Status != "verified" {
			continue
		}
		check, e := proofCheck(l, row.visionKey, row.checkKey, reg.OCRProviderTerms)
		if e != nil {
			return nil, e
		}
		contents, e := readCheckerInput(filepath.Join(work, "ocr", "vision", row.visionKey), true)
		if e != nil {
			return nil, e
		}
		checkBundle, e := readBundleDirectory(row.checkPath, "check")
		if e != nil {
			return nil, e
		}
		if hashLine(contents.Manifest) != checkBundle.Check.VisionManifestSHA256 || hashLine(checkBundle.Manifest) != *row.Checker.ManifestSHA256 || (row.Vision.Status == "verified" && hashLine(contents.Manifest) != *row.Vision.ManifestSHA256) || check.binding.CheckManifestSHA256 != *row.Checker.ManifestSHA256 {
			return nil, errors.New("OCR evidence changed during gate")
		}
		decision, e := fallbackDecision(check, contents.Pages, waivers, row.Vision.Status == "verified", row.optIn)
		if e != nil {
			return nil, fmt.Errorf("validate OCR waiver: %w", e)
		}
		decisions[key] = decision
	}
	return decisions, nil
}
