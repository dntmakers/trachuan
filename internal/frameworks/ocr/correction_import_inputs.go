package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func importCorrectionInputs(ctx context.Context, l *ledger, reg *registry.Registry, code, version, sourceDigest string, options AgentExportOptions) (correctionInput, error) {
	var in correctionInput
	var edition *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			if edition != nil {
				return in, errors.New("duplicate edition")
			}
			edition = f
		}
	}
	if edition == nil || edition.OCR == nil || edition.OCR.SchemaVersion != 3 || edition.OCR.Correction == nil || edition.OCR.Correction.Recipe != correctionRecipeID || edition.OCR.Correction.Terms != correctionTermsID {
		return in, errors.New("invalid correction registry")
	}
	var file *registry.File
	for i := range edition.Files {
		f := &edition.Files[i]
		if f.Path == edition.OCR.Source {
			if file != nil {
				return in, errors.New("duplicate PDF")
			}
			file = f
		}
	}
	if file == nil || file.Format != "pdf" || options.ReadPDF == nil {
		return in, errors.New("missing OCR PDF")
	}
	pdf, err := options.ReadPDF(*file)
	if err != nil {
		return in, err
	}
	if int64(len(pdf)) != file.Size || hashLine(pdf) != file.SHA256 {
		return in, errors.New("OCR PDF mismatch")
	}
	e := captureEdition{row: captureRow{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: file.SHA256}, edition: *edition, pdf: pdf}
	row, err := captureVisionSelection(ctx, l, e, reg.OCRProviderTerms, options.Count, options.Layout, options.Renderer)
	if err != nil {
		return in, correctionImportPhase("vision", err)
	}
	if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
		return in, correctionImportPhase("vision", errors.New("vision bundle not verified"))
	}
	vision, err := readBundle(l.work, "vision", row.visionKey)
	if err != nil {
		return in, correctionImportPhase("vision", err)
	}
	if hashLine(vision.Manifest) != *row.Vision.ManifestSHA256 {
		return in, correctionImportPhase("vision", errors.New("vision bundle changed"))
	}
	return correctionInputFor(l, row.visionKey, vision, sourceDigest, edition.OCR, reg.OCRProviderTerms)
}

func correctionInputFor(l *ledger, visionKey string, vision bundleContents, sourceDigest string, ocr *registry.OCR, terms map[string]registry.OCRTerms) (correctionInput, error) {
	return correctionInputWithin(l, visionKey, vision, sourceDigest, ocr, terms, maxCorrectionDepth-1)
}

func correctionInputWithin(l *ledger, visionKey string, vision bundleContents, sourceDigest string, ocr *registry.OCR, terms map[string]registry.OCRTerms, limit int) (correctionInput, error) {
	var in correctionInput
	digest, ok := captureTerm(terms, correctionTermsID, "coding-agents")
	if !ok {
		return in, errors.New("invalid correction terms")
	}
	term := terms[correctionTermsID]
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return in, err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil {
		return in, err
	}
	base, err := resolveCorrectionBaseWithin(l, visionKey, vision, sourceDigest, ocr, terms, limit)
	if err != nil {
		return in, err
	}
	return correctionInput{visionKey: visionKey, vision: vision, sourceDigest: sourceDigest, findings: base.source.result.Findings, termsDigest: digest, termsStart: start, termsEnd: end.AddDate(0, 0, 1), inputAt: base.inputAt, proofSequence: base.proofSequence, pages: base.pages, inputSHA256: base.inputSHA256, depth: base.depth}, nil
}

func latestProofRecord(l *ledger, visionKey string, visionPrefix ledgerPrefix, source checkManifest) (time.Time, uint64, error) {
	var latest time.Time
	var sequence uint64
	for _, prefix := range []ledgerPrefix{visionPrefix, source.Ledger} {
		if prefix.LedgerID != l.id || prefix.Sequence < 0 || prefix.Sequence >= int64(len(l.records)) {
			return time.Time{}, 0, errors.New("invalid proof prefix")
		}
		record := l.records[prefix.Sequence]
		raw, err := json.Marshal(record)
		if err != nil || hashLine(raw) != prefix.SHA256 {
			return time.Time{}, 0, errors.New("proof prefix mismatch")
		}
		sequence = max(sequence, record.Sequence)
	}
	visionAttempts, err := replayLedger(l.records[:visionPrefix.Sequence+1])
	if err != nil {
		return time.Time{}, 0, err
	}
	checkAttempts, err := replayLedger(l.records[:source.Ledger.Sequence+1])
	if err != nil {
		return time.Time{}, 0, err
	}
	var checkKey string
	if source.SchemaVersion == 2 {
		checkKey = l.records[source.Ledger.Sequence].CheckKey
	} else {
		checkKey, err = (checkerKey{VisionManifest: source.VisionManifestSHA256, Recipe: source.Recipe.SHA256, Terms: source.TermsSHA256}).digest()
		if err != nil {
			return time.Time{}, 0, err
		}
	}
	visionCount, checkCount := 0, 0
	for _, record := range l.records[:sequence+1] {
		selected := false
		if record.Kind == "page" && int64(record.Sequence) <= visionPrefix.Sequence {
			attempt, ok := visionAttempts[record.ID]
			selected = ok && attempt.record.Kind == "vision" && attempt.record.Bundle == visionKey && attempt.state == stateSucceeded && !attempt.superseded
			if selected {
				visionCount++
			}
		}
		if record.Kind == "complete" && int64(record.Sequence) <= source.Ledger.Sequence {
			attempt, ok := checkAttempts[record.ID]
			selected = ok && (attempt.record.Kind == "claude" || attempt.record.Kind == "openai") && attempt.record.CheckKey == checkKey && attempt.state == stateSucceeded && !attempt.superseded
			if selected {
				checkCount++
			}
		}
		if source.SchemaVersion == 2 && int64(record.Sequence) == source.Ledger.Sequence && record.Kind == "agent_check" && record.CheckKey == checkKey {
			selected = true
			checkCount++
		}
		if selected {
			at, err := utcTime(record.At)
			if err != nil {
				return time.Time{}, 0, err
			}
			if at.After(latest) {
				latest = at
			}
		}
	}
	if visionCount == 0 || checkCount != 1 {
		return time.Time{}, 0, errors.New("missing proof terminal")
	}
	return latest, sequence, nil
}
