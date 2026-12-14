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

func (s CaptureService) Capture(ctx context.Context, request build.OCRCaptureRequest) ([]CapturedFile, error) {
	return captureRequest(ctx, request, s.Renderer)
}

func (CaptureService) Verify(root string, reg *registry.Registry, bound map[string]string, selection int) error {
	_, err := verifyReplayVersion(root, reg, bound, selection)
	return err
}

func Capture(ctx context.Context, registryBytes []byte, table parse.Table, workRoot, outDir string, pageCounter func(context.Context, []byte) (int, error), renderer VisionRenderer) ([]CapturedFile, error) {
	return captureRequest(ctx, build.OCRCaptureRequest{Registry: registryBytes, Table: table, Work: workRoot, Output: outDir, Count: pageCounter, Selection: 1}, renderer)
}

func captureRequest(ctx context.Context, request build.OCRCaptureRequest, renderer VisionRenderer) ([]CapturedFile, error) {
	if request.Selection != 1 && request.Selection != 2 {
		return nil, errors.New("unsupported OCR selection version")
	}
	reg, err := registry.ParseForCapture(bytes.NewReader(request.Registry), request.Table)
	if err != nil {
		return nil, fmt.Errorf("parse OCR registry: %w", err)
	}
	if request.Selection == 1 && request.Approvals != nil {
		return nil, errors.New("OCR approvals need selection 2")
	}
	if request.Selection == 2 {
		if _, err = approvalPolicy(reg, request.Approvals); err != nil {
			return nil, err
		}
	}
	hasOCR := false
	for _, edition := range reg.Frameworks {
		if edition.Parser != "" && edition.OCR != nil {
			hasOCR = true
		}
	}
	if !hasOCR {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if err = build.WriteEmptyOCRSelection(request.Output); err != nil {
			return nil, fmt.Errorf("seal OCR capture: %w", err)
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		return []CapturedFile{{Path: "ocr/selection.jsonl", Size: 0, SHA256: hashLine(nil)}}, nil
	}
	home, err := accountHome()
	if err != nil {
		return nil, err
	}
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	return captureParsedWith(ctx, reg, managed, request.Work, request.Output, request.Count, renderer, request.Waivers, request.Selection)
}

func captureParsed(ctx context.Context, reg *registry.Registry, managed, workRoot, outDir string, pageCounter func(context.Context, []byte) (int, error), renderer VisionRenderer) ([]CapturedFile, error) {
	return captureParsedWith(ctx, reg, managed, workRoot, outDir, pageCounter, renderer, nil, 1)
}

func captureParsedWith(ctx context.Context, reg *registry.Registry, managed, workRoot, outDir string, pageCounter func(context.Context, []byte) (int, error), renderer VisionRenderer, waiverBytes []byte, selection int) (files []CapturedFile, resultErr error) {
	policy := selectionPolicy{version: selection}
	if selection == 2 && waiverBytes != nil {
		waivers, err := parseWaivers(waiverBytes, reg)
		if err != nil {
			return nil, fmt.Errorf("parse OCR waivers: %w", err)
		}
		policy.waivers = waivers
	}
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
	read := func(file registry.File) ([]byte, error) {
		return reg.ReadAt(filepath.Join(outDir, "files"), file.Path, reg.ParserTable)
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
	rows, err := captureSelectionWith(ctx, nil, l, true, reg, read, pageCounter, layout, renderer, policy)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	refs, err := sealCapturedRows(l, rows, reg, workRoot, outDir, policy)
	if err != nil {
		return nil, err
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

func sealCapturedRows(l *ledger, rows []captureRow, reg *registry.Registry, workRoot, outDir string, policy selectionPolicy) (map[string]fileReference, error) {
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
	if policy.version == 2 {
		if err = verifyCapturedSelection(outDir, reg, refs, policy.waivers, rows); err != nil {
			return nil, err
		}
	}
	return refs, nil
}
