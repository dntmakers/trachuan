package ocr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

const correctionTermsID = "coding-agents-2026-12-01"
const correctionRecipeID = "agent-sol/framework-ocr-correct-1"

func ExportCorrectionBatches(ctx context.Context, work string, reg *registry.Registry, code, version, handoff string, options AgentExportOptions) (run string, count int, result error) {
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
	return exportCorrectionLocked(ctx, l, reg, code, version, handoff, options, time.Now())
}
func exportCorrectionLocked(ctx context.Context, l *ledger, reg *registry.Registry, code, version, handoff string, options AgentExportOptions, now time.Time) (string, int, error) {
	if l == nil || reg == nil {
		return "", 0, errors.New("missing export state")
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
	if selected == nil || selected.OCR == nil || selected.OCR.SchemaVersion != 3 || selected.OCR.Correction == nil || selected.OCR.Correction.Recipe != correctionRecipeID || selected.OCR.Correction.Terms != correctionTermsID {
		return "", 0, errors.New("invalid correction registry")
	}
	terms, ok := captureTerm(reg.OCRProviderTerms, correctionTermsID, "coding-agents")
	if !ok {
		return "", 0, errors.New("invalid correction terms")
	}
	term := reg.OCRProviderTerms[correctionTermsID]
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return "", 0, err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil || now.Before(start) || !now.Before(end.AddDate(0, 0, 1)) {
		return "", 0, errors.New("correction terms window closed")
	}
	request, err := readCorrectionRequest(l.work, handoff, code, version)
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
	if file == nil || file.Format != "pdf" || options.ReadPDF == nil {
		return "", 0, errors.New("missing PDF")
	}
	pdf, err := options.ReadPDF(*file)
	if err != nil {
		return "", 0, err
	}
	if int64(len(pdf)) != file.Size || hashLine(pdf) != file.SHA256 {
		return "", 0, errors.New("PDF mismatch")
	}
	edition := captureEdition{row: captureRow{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: file.SHA256}, edition: *selected, pdf: pdf}
	row, err := captureVisionSelection(ctx, l, edition, reg.OCRProviderTerms, options.Count, options.Layout, options.Renderer)
	if err != nil {
		return "", 0, err
	}
	if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
		return "", 0, errors.New("vision not verified")
	}
	vision, err := readBundle(l.work, "vision", row.visionKey)
	if err != nil {
		return "", 0, err
	}
	if hashLine(vision.Manifest) != *row.Vision.ManifestSHA256 {
		return "", 0, errors.New("vision bundle changed")
	}
	bound, err := resolveCorrectionSource(l, row.visionKey, *row.Vision.ManifestSHA256, request.InputManifestSHA256, selected.OCR.Checkers, reg.OCRProviderTerms)
	if err != nil {
		return "", 0, err
	}
	if bound.result == nil || bound.result.WrongDocument || len(bound.result.Findings) == 0 {
		return "", 0, errors.New("ineligible source check")
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return "", 0, err
	}
	run := hex.EncodeToString(id[:])
	if err = ensureCorrectionRunUnused(l, run); err != nil {
		return "", 0, err
	}
	recipe, recipeDigest, err := encodeCorrectionRecipe()
	if err != nil {
		return "", 0, err
	}
	batches, findings, err := encodeCorrectionBatches(run, vision, request.InputManifestSHA256, recipeDigest, correctionTermsID, terms, bound.result.Findings)
	if err != nil {
		return "", 0, err
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return "", 0, err
	}
	if err = seq.publishCorrection(run, row.visionKey, vision, recipe, batches, findings); err != nil {
		return "", 0, err
	}
	return run, len(findings), nil
}

func ensureCorrectionRunUnused(l *ledger, run string) error {
	if !validHex(run, 32) {
		return errors.New("invalid run ID")
	}
	for _, r := range l.records {
		if r.AgentRunID == run {
			return errors.New("run already used")
		}
	}
	root := filepath.Join(l.work, "ocr")
	for _, kind := range []string{"agent", "agent-results", "correction"} {
		exists, err := checkedAgentPath(root, []string{kind, run})
		if err != nil {
			return fmt.Errorf("check existing run: %w", err)
		}
		if exists {
			return errors.New("run already used")
		}
	}
	exists, err := checkedAgentPath(root, []string{"handoff-results"})
	if err != nil {
		return fmt.Errorf("check run outcome directory: %w", err)
	}
	if exists {
		if err = rejectAgentHandoffOutcome(l, agentHandoff{RunID: run}); err != nil {
			return fmt.Errorf("check run outcome: %w", err)
		}
	}
	return nil
}
