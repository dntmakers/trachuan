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
		return in, err
	}
	if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
		return in, errors.New("vision bundle not verified")
	}
	vision, err := readBundle(l.work, "vision", row.visionKey)
	if err != nil {
		return in, err
	}
	if hashLine(vision.Manifest) != *row.Vision.ManifestSHA256 {
		return in, errors.New("vision bundle changed")
	}
	return correctionInputFor(l, row.visionKey, vision, sourceDigest, edition.OCR.Checkers, reg.OCRProviderTerms)
}

func correctionInputFor(l *ledger, visionKey string, vision bundleContents, sourceDigest string, checkers []registry.OCRChecker, terms map[string]registry.OCRTerms) (correctionInput, error) {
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
	bound, source, err := resolveCorrectionSourceBundle(l, visionKey, hashLine(vision.Manifest), sourceDigest, checkers, terms)
	if err != nil {
		return in, err
	}
	if bound.result == nil || bound.result.WrongDocument || len(bound.result.Findings) == 0 {
		return in, errors.New("ineligible source check")
	}
	at, sequence, err := latestProofRecord(l, vision.Vision.Ledger, source.Ledger)
	if err != nil {
		return in, err
	}
	return correctionInput{visionKey: visionKey, vision: vision, sourceDigest: sourceDigest, findings: bound.result.Findings, termsDigest: digest, termsStart: start, termsEnd: end.AddDate(0, 0, 1), inputAt: at, proofSequence: sequence}, nil
}

func latestProofRecord(l *ledger, prefixes ...ledgerPrefix) (time.Time, uint64, error) {
	var latest time.Time
	var sequence uint64
	for _, prefix := range prefixes {
		if prefix.LedgerID != l.id || prefix.Sequence < 0 || prefix.Sequence >= int64(len(l.records)) {
			return time.Time{}, 0, errors.New("invalid proof prefix")
		}
		record := l.records[prefix.Sequence]
		raw, err := json.Marshal(record)
		if err != nil || hashLine(raw) != prefix.SHA256 {
			return time.Time{}, 0, errors.New("proof prefix mismatch")
		}
		at, err := utcTime(record.At)
		if err != nil {
			return time.Time{}, 0, err
		}
		if at.After(latest) {
			latest = at
		}
		sequence = max(sequence, record.Sequence)
	}
	return latest, sequence, nil
}
