package ocr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type AgentExportOptions struct {
	ReadPDF                func(registry.File) ([]byte, error)
	Count                  func(context.Context, []byte) (int, error)
	Layout                 func(context.Context, []byte) ([]string, error)
	Renderer               VisionRenderer
	prepareRecoveryHandoff func([]byte) error
	handoffCandidate       *agentHandoff
	handoffState           *verifiedAgentState
}

func ExportAgentBatches(ctx context.Context, work string, reg *registry.Registry, code, version string, options AgentExportOptions) (run string, count int, result error) {
	home, err := accountHome()
	if err != nil {
		return "", 0, err
	}
	managed, err := managedForHome(home, false)
	if err != nil {
		return "", 0, err
	}
	l, err := openLedgerWithContext(ctx, managed, work, time.Now)
	if err != nil {
		return "", 0, err
	}
	defer func() { result = errors.Join(result, l.Close()) }()
	return exportAgentLocked(ctx, l, reg, code, version, options.ReadPDF, options.Count, options.Layout, options.Renderer, time.Now())
}

func exportAgentLocked(ctx context.Context, l *ledger, reg *registry.Registry, code, version string, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer, now time.Time) (string, int, error) {
	if reg == nil || l == nil {
		return "", 0, errors.New("missing agent export registry or ledger")
	}
	if err := cleanupCompletedAgentExports(l); err != nil {
		return "", 0, err
	}
	var selected *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			if selected != nil {
				return "", 0, errors.New("duplicate edition")
			}
			selected = f
		}
	}
	if selected == nil || selected.OCR == nil {
		return "", 0, errors.New("missing OCR edition")
	}
	terms, err := agentExportTerms(reg, *selected, now)
	if err != nil {
		return "", 0, err
	}
	var file *registry.File
	for i := range selected.Files {
		f := &selected.Files[i]
		if f.Path == selected.OCR.Source {
			if file != nil {
				return "", 0, errors.New("duplicate PDF")
			}
			file = f
		}
	}
	if file == nil || file.Format != "pdf" || read == nil {
		return "", 0, errors.New("missing OCR PDF")
	}
	pdf, err := read(*file)
	if err != nil {
		return "", 0, err
	}
	if int64(len(pdf)) != file.Size || hashLine(pdf) != file.SHA256 {
		return "", 0, errors.New("OCR PDF mismatch")
	}
	e := captureEdition{row: captureRow{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: file.SHA256}, edition: *selected, pdf: pdf}
	row, err := captureVisionSelection(ctx, l, e, reg.OCRProviderTerms, count, layout, renderer)
	if err != nil {
		return "", 0, err
	}
	if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
		return "", 0, errors.New("vision bundle not verified")
	}
	bundle, err := readBundle(l.work, "vision", row.visionKey)
	if err != nil {
		return "", 0, err
	}
	if hashLine(bundle.Manifest) != *row.Vision.ManifestSHA256 {
		return "", 0, errors.New("vision bundle changed")
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return "", 0, err
	}
	run := hex.EncodeToString(id[:])
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		return "", 0, err
	}
	batches, n, err := encodeAgentBatches(run, bundle, recipe, agentTermsID, terms)
	if err != nil {
		return "", 0, err
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return "", 0, err
	}
	if err = sequence.publishAgent(run, row.visionKey, bundle, batches); err != nil {
		return "", 0, err
	}
	return run, n, nil
}
