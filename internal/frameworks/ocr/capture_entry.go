package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/pdftext"
	"danny.vn/trachuan/internal/releaseverify"
)

type CapturedFile = build.CapturedFile

type CaptureService struct{ Renderer VisionRenderer }

func (s CaptureService) Capture(ctx context.Context, data []byte, table parse.Table, work, output string, count func(context.Context, []byte) (int, error)) ([]CapturedFile, error) {
	return Capture(ctx, data, table, work, output, count, s.Renderer)
}

func (CaptureService) Verify(root string, reg *registry.Registry, bound map[string]string) error {
	_, err := VerifyReplay(root, reg, bound)
	return err
}

func Capture(ctx context.Context, registryBytes []byte, table parse.Table, workRoot, outDir string, pageCounter func(context.Context, []byte) (int, error), renderer VisionRenderer) ([]CapturedFile, error) {
	reg, err := registry.ParseForCapture(bytes.NewReader(registryBytes), table)
	if err != nil {
		return nil, fmt.Errorf("parse OCR registry: %w", err)
	}
	hasOCR := false
	for _, edition := range reg.Frameworks {
		if edition.Parser != "" && edition.OCR != nil {
			hasOCR = true
			break
		}
	}
	if !hasOCR {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		output, openErr := releaseverify.OpenPrivateDirectory(outDir)
		if openErr != nil {
			return nil, fmt.Errorf("open capture output: %w", openErr)
		}
		defer func() { _ = output.Close() }()
		refs, sealErr := sealCapture(nil, nil, nil, nil, output)
		if sealErr != nil {
			return nil, fmt.Errorf("seal OCR capture: %w", sealErr)
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		ref := refs["ocr/selection.jsonl"]
		return []CapturedFile{{Path: "ocr/selection.jsonl", Size: ref.Size, SHA256: ref.SHA256}}, nil
	}
	home, err := accountHome()
	if err != nil {
		return nil, err
	}
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	return captureParsed(ctx, reg, managed, workRoot, outDir, pageCounter, renderer)
}

func captureParsed(ctx context.Context, reg *registry.Registry, managed, workRoot, outDir string, pageCounter func(context.Context, []byte) (int, error), renderer VisionRenderer) (files []CapturedFile, resultErr error) {
	l, err := openLedgerState(ctx, managed, workRoot, time.Now, true)
	if err != nil && !errors.Is(err, errOCRNotInitialized) {
		return nil, fmt.Errorf("open OCR ledger: %w", err)
	}
	if l != nil {
		defer func() {
			if closeErr := l.Close(); closeErr != nil {
				files = nil
				resultErr = errors.Join(resultErr, closeErr)
			}
		}()
	}
	read := func(file registry.File) ([]byte, error) { return reg.ReadAt(filepath.Join(outDir, "files"), file.Path) }
	layout := func(ctx context.Context, data []byte) ([]string, error) {
		extractor, extractErr := pdftext.NewExtractor(ctx, pdftext.NewLimiter())
		if extractErr != nil {
			return nil, extractErr
		}
		doc, cancel := extractor.Open(ctx, data)
		defer cancel()
		return doc.Layout()
	}
	rows, err := captureSelectionState(ctx, nil, l, true, reg, read, pageCounter, layout, renderer)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	output, err := releaseverify.OpenPrivateDirectory(outDir)
	if err != nil {
		return nil, fmt.Errorf("open capture output: %w", err)
	}
	defer func() { _ = output.Close() }()
	var source, ledgerFile *os.File
	if l != nil {
		source, err = releaseverify.OpenPrivateDirectory(filepath.Join(workRoot, "ocr"))
		if err != nil {
			return nil, fmt.Errorf("open OCR source: %w", err)
		}
		defer func() { _ = source.Close() }()
		ledgerFile = l.file
	}
	refs, err := sealCapture(rows, source, ledgerFile, liveApprovalReader(workRoot), output)
	if err != nil {
		return nil, fmt.Errorf("seal OCR capture: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	files = make([]CapturedFile, 0, len(refs))
	for name, ref := range refs {
		files = append(files, CapturedFile{Path: name, Size: ref.Size, SHA256: ref.SHA256})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}
