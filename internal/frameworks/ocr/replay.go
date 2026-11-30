package ocr

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
)

type EditionKey = build.OCREditionKey

type BoundCheck = boundCheck

func VerifyReplay(root string, reg *registry.Registry, bound map[string]string) (map[EditionKey]*BoundCheck, error) {
	checks, err := verifyReplay(root, reg, selectionReader(root, reg, bound))
	if err != nil {
		return nil, fmt.Errorf("OCR snapshot integrity: %w", err)
	}
	return checks, nil
}

func verifyReplay(root string, reg *registry.Registry, sealed sealedFileReader) (map[EditionKey]*BoundCheck, error) {
	if reg == nil {
		return nil, errors.New("missing registry")
	}
	data, err := sealed.read("ocr/selection.jsonl", maxSelectionBytes)
	if err != nil {
		return nil, err
	}
	rows, err := decodeBundleSelection(data)
	if err != nil {
		return nil, err
	}
	editions := make([]registry.Framework, 0)
	for _, f := range reg.Frameworks {
		if f.Parser != "" && f.OCR != nil {
			editions = append(editions, f)
		}
	}
	sort.Slice(editions, func(i, j int) bool {
		if editions[i].Code != editions[j].Code {
			return editions[i].Code < editions[j].Code
		}
		return editions[i].Version < editions[j].Version
	})
	if len(rows) != len(editions) {
		return nil, errors.New("selection editions mismatch")
	}
	checks := make(map[EditionKey]*BoundCheck)
	source := sealedBundleSource{root: root, sealed: &sealed}
	for i, row := range rows {
		f := editions[i]
		var pdf string
		for _, file := range f.Files {
			if file.Path == f.OCR.Source {
				pdf = file.SHA256
				break
			}
		}
		if row.Code != f.Code || row.Version != f.Version || row.PDFSHA256 != pdf {
			return nil, errors.New("selection identity mismatch")
		}
		var v visionManifest
		var c checkManifest
		if row.Checker.Status == "verified" {
			path, e := source.path("check", *row.Checker.ManifestSHA256)
			if e != nil {
				return nil, e
			}
			b, e := sealed.readPath(filepath.Join(path, "manifest.json"), 1024*1024)
			if e != nil {
				return nil, e
			}
			c, e = decodeCheckManifest(b)
			if e != nil || hashLine(b) != *row.Checker.ManifestSHA256 {
				return nil, errors.New("checker manifest mismatch")
			}
			if c.Code != row.Code || c.Version != row.Version || c.PDFSHA256 != row.PDFSHA256 {
				return nil, errors.New("checker identity mismatch")
			}
			selected := f.OCR.Checkers
			if f.OCR.SchemaVersion != 2 {
				selected = []registry.OCRChecker{{CheckerTerms: f.OCR.CheckerTerms, CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1"}}
			}
			candidates, candidateErr := checkerCandidates(selected, c.VisionManifestSHA256, reg.OCRProviderTerms)
			if candidateErr != nil {
				return nil, candidateErr
			}
			matched := false
			for _, candidate := range candidates {
				if candidate.valid && candidate.termsID == c.TermsID && candidate.key.Terms == c.TermsSHA256 && candidate.key.Recipe == c.Recipe.SHA256 {
					matched = true
					break
				}
			}
			if !matched {
				return nil, errors.New("checker selection mismatch")
			}
		}
		visionDigest, layout := "", "vision"
		if row.Vision.Status == "verified" {
			visionDigest = *row.Vision.ManifestSHA256
		} else if row.Checker.Status == "verified" {
			visionDigest, layout = c.VisionManifestSHA256, "check-input"
		}
		if visionDigest == "" {
			continue
		}
		path, e := source.path(layout, visionDigest)
		if e != nil {
			return nil, e
		}
		b, e := sealed.readPath(filepath.Join(path, "manifest.json"), 1024*1024)
		if e != nil {
			return nil, e
		}
		v, e = decodeVisionManifest(b)
		if e != nil || hashLine(b) != visionDigest {
			return nil, errors.New("vision manifest mismatch")
		}
		visionTerms, _ := captureTerm(reg.OCRProviderTerms, f.OCR.VisionTerms, "google-vision")
		if v.Code != row.Code || v.Version != row.Version || v.PDFSHA256 != row.PDFSHA256 || v.TermsID != f.OCR.VisionTerms || v.TermsSHA256 != visionTerms {
			return nil, errors.New("vision identity mismatch")
		}
		id := v.Ledger.LedgerID
		if row.Checker.Status == "verified" {
			id = c.Ledger.LedgerID
		}
		verified, e := readSealedLedger(sealed, id)
		if e != nil {
			return nil, e
		}
		if row.Vision.Status == "verified" {
			if e = verifyVisionFromSource(source, visionDigest, verified, sealedApprovalReader(sealed), reg.OCRProviderTerms); e != nil {
				return nil, e
			}
		}
		if row.Checker.Status == "verified" {
			check, e := proofCheckFromSource(source, layout, visionDigest, *row.Checker.ManifestSHA256, verified, sealedApprovalReader(sealed), reg.OCRProviderTerms)
			if e != nil {
				return nil, e
			}
			checks[EditionKey{Code: row.Code, Version: row.Version}] = check
		}
	}
	return checks, nil
}
