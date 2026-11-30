package ocr

import (
	"context"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func ImportAgentBatches(ctx context.Context, work string, reg *registry.Registry, code, version, run string, options AgentExportOptions) (output AgentImportResult, result error) {
	if !validHex(run, 32) {
		return output, errors.New("invalid agent run")
	}
	home, err := accountHome()
	if err != nil {
		return output, err
	}
	return importAgentForHome(ctx, home, work, reg, code, version, run, options)
}

func importAgentForHome(ctx context.Context, home, work string, reg *registry.Registry, code, version, run string, options AgentExportOptions) (output AgentImportResult, result error) {
	managed, err := managedForHome(home, false)
	if err != nil {
		return output, err
	}
	l, err := openLedgerWithContext(ctx, managed, work, time.Now)
	if err != nil {
		return output, err
	}
	defer func() { result = errors.Join(result, l.Close()) }()
	return importAgentLocked(ctx, l, reg, code, version, run, options)
}

func importAgentLocked(ctx context.Context, l *ledger, reg *registry.Registry, code, version, run string, options AgentExportOptions) (AgentImportResult, error) {
	var output AgentImportResult
	if reg == nil || l == nil || !validHex(run, 32) {
		return output, errors.New("invalid agent import")
	}
	if err := cleanupCompletedAgentExports(l); err != nil {
		return output, err
	}
	recovery, err := agentRecoveryPresent(l, run)
	if err != nil {
		return output, err
	}
	var edition *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			if edition != nil {
				return output, errors.New("duplicate edition")
			}
			edition = f
		}
	}
	if edition == nil || edition.OCR == nil {
		return output, errors.New("missing OCR edition")
	}
	term, ok := reg.OCRProviderTerms[agentTermsID]
	if !ok {
		return output, errors.New("missing agent terms")
	}
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return output, err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil {
		return output, err
	}
	end = end.AddDate(0, 0, 1)
	terms, err := agentExportTerms(reg, *edition, start)
	if err != nil {
		return output, err
	}
	var file *registry.File
	for i := range edition.Files {
		f := &edition.Files[i]
		if f.Path == edition.OCR.Source {
			if file != nil {
				return output, errors.New("duplicate PDF")
			}
			file = f
		}
	}
	if file == nil || file.Format != "pdf" || options.ReadPDF == nil {
		return output, errors.New("missing OCR PDF")
	}
	pdf, err := options.ReadPDF(*file)
	if err != nil {
		return output, err
	}
	if int64(len(pdf)) != file.Size || hashLine(pdf) != file.SHA256 {
		return output, errors.New("OCR PDF mismatch")
	}
	e := captureEdition{row: captureRow{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: file.SHA256}, edition: *edition, pdf: pdf}
	row, err := captureVisionSelection(ctx, l, e, reg.OCRProviderTerms, options.Count, options.Layout, options.Renderer)
	if err != nil {
		return output, err
	}
	if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
		return output, errors.New("vision bundle not verified")
	}
	vision, err := readBundle(l.work, "vision", row.visionKey)
	if err != nil {
		return output, err
	}
	if hashLine(vision.Manifest) != *row.Vision.ManifestSHA256 {
		return output, errors.New("vision bundle changed")
	}
	if recovery {
		return recoverAgentVerified(l, run, row.visionKey, vision, terms, start, end, time.Now)
	}
	return importAgentVerified(l, run, row.visionKey, vision, terms, start, end, time.Now)
}
