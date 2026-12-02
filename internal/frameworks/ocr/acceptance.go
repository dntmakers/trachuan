package ocr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type acceptanceDecision struct {
	SchemaVersion         int     `json:"schema_version"`
	Code                  string  `json:"code"`
	Version               string  `json:"version"`
	PDFSHA256             string  `json:"pdf_sha256"`
	ReadingManifestSHA256 *string `json:"reading_manifest_sha256"`
	CheckManifestSHA256   *string `json:"check_manifest_sha256"`
	Verdict               *string `json:"verdict"`
	Admitted              bool    `json:"admitted"`
	PagesSHA256           *string `json:"pages_sha256"`
}

func AcceptEdition(ctx context.Context, source, work string, reg *registry.Registry, code, version string, options AgentExportOptions) (string, error) {
	home, err := accountHome()
	if err != nil {
		return "", err
	}
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	return acceptSourceEdition(ctx, managed, source, work, reg, code, version, options, nil)
}

func acceptSourceEdition(ctx context.Context, managed, source, work string, reg *registry.Registry, code, version string, options AgentExportOptions, clock func() time.Time) (string, error) {
	waivers, err := readLocalWaivers(source)
	if err != nil {
		return "", err
	}
	return acceptEdition(ctx, managed, work, reg, waivers, code, version, options, clock)
}

func acceptEdition(ctx context.Context, managed, work string, reg *registry.Registry, waiverBytes []byte, code, version string, options AgentExportOptions, clock func() time.Time) (run string, resultErr error) {
	if reg == nil {
		return "", errors.New("OCR registry missing")
	}
	var waivers *waiverFile
	if waiverBytes != nil {
		var err error
		if waivers, err = parseWaivers(waiverBytes, reg); err != nil {
			return "", fmt.Errorf("parse OCR waivers: %w", err)
		}
	}
	edition, file, err := acceptanceEdition(reg, code, version)
	if err != nil {
		return "", err
	}
	if clock == nil {
		clock = time.Now
	}
	l, err := openLedgerState(ctx, managed, work, clock, true)
	if err != nil {
		return "", fmt.Errorf("open OCR ledger: %w", err)
	}
	defer func() {
		if e := l.Close(); e != nil {
			resultErr = errors.Join(resultErr, e)
		}
	}()
	if options.ReadPDF == nil {
		return "", errors.New("OCR PDF source missing")
	}
	pdf, err := options.ReadPDF(file)
	if err != nil {
		return "", fmt.Errorf("read OCR PDF: %w", err)
	}
	if int64(len(pdf)) != file.Size || hashLine(pdf) != file.SHA256 {
		return "", errors.New("OCR PDF source mismatch")
	}
	e := captureEdition{row: captureRow{SchemaVersion: 2, Code: code, Version: version, PDFSHA256: file.SHA256}, edition: edition, pdf: pdf}
	row, err := captureEditionSelectionWith(ctx, l, e, reg.OCRProviderTerms, options.Count, options.Layout, options.Renderer, selectionPolicy{version: 2, waivers: waivers})
	if err != nil {
		return "", err
	}
	gate, err := localGateRow(l, work, reg, row, waivers)
	if err != nil {
		return "", err
	}
	decision := acceptanceDecision{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: file.SHA256, ReadingManifestSHA256: gate.reading, CheckManifestSHA256: gate.check, Verdict: gate.verdict, Admitted: gate.decision.Admitted}
	var reading *acceptanceReading
	if gate.decision.Admitted {
		if reading, err = resolvedReading(work, row, gate); err != nil {
			return "", err
		}
		decision.PagesSHA256 = &reading.ref.SHA256
	}
	data, err := encodeAcceptanceDecision(decision)
	if err != nil {
		return "", err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return "", err
	}
	run = hex.EncodeToString(id[:])
	renamed, err := publishAcceptance(l, run, data, reading)
	if err != nil && !renamed {
		return "", err
	}
	return run, err
}

func acceptanceEdition(reg *registry.Registry, code, version string) (registry.Framework, registry.File, error) {
	var selected *registry.Framework
	for i := range reg.Frameworks {
		if reg.Frameworks[i].Code == code && reg.Frameworks[i].Version == version {
			if selected != nil {
				return registry.Framework{}, registry.File{}, errors.New("duplicate edition")
			}
			selected = &reg.Frameworks[i]
		}
	}
	if selected == nil || selected.OCR == nil {
		return registry.Framework{}, registry.File{}, errors.New("edition has no registered OCR source")
	}
	for _, file := range selected.Files {
		if file.Path == selected.OCR.Source {
			return *selected, file, nil
		}
	}
	return registry.Framework{}, registry.File{}, errors.New("OCR PDF source missing")
}

type acceptanceReading struct {
	rows []bundlePage
	ref  fileReference
}

func resolvedReading(work string, row captureRow, gate gateReading) (*acceptanceReading, error) {
	images, expected := gate.images, gate.pagesSHA256
	if row.correction != nil {
		if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
			return nil, errors.New("corrected reading without verified Vision")
		}
		vision, err := readCheckerInput(filepath.Join(work, "ocr", "vision", row.visionKey), true)
		if err != nil {
			return nil, err
		}
		corrected, err := readCorrectedBundleDirectory(row.correction.path, nil)
		if err != nil {
			return nil, err
		}
		if hashLine(vision.Manifest) != *row.Vision.ManifestSHA256 || hashLine(corrected.manifestBytes) != row.correction.choice.manifestSHA256 || corrected.manifest.VisionManifestSHA256 != *row.Vision.ManifestSHA256 {
			return nil, errors.New("OCR evidence changed during acceptance")
		}
		images, expected = vision.Vision.Images, corrected.manifest.PagesSHA256
	}
	if len(images) != len(gate.decision.Pages) || !validHex(expected, 64) {
		return nil, errors.New("resolved reading does not match its images")
	}
	rows := make([]bundlePage, len(images))
	for i, text := range gate.decision.Pages {
		rows[i] = bundlePage{Page: i + 1, Text: text, ImageSHA256: images[i].SHA256}
	}
	size, err := writeBundlePages(io.Discard, rows)
	if err != nil {
		return nil, err
	}
	return &acceptanceReading{rows: rows, ref: fileReference{SHA256: expected, Size: size}}, nil
}

func encodeAcceptanceDecision(d acceptanceDecision) ([]byte, error) {
	data, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	if !validBundleJSON(data) {
		return nil, errors.New("invalid acceptance decision")
	}
	return data, nil
}
