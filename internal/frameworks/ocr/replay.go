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

type replayedSelection struct {
	check       *boundCheck
	pages       []bundlePage
	pagesSHA256 string
}

func VerifyReplay(root string, reg *registry.Registry, bound map[string]string) (map[EditionKey]*BoundCheck, error) {
	selections, err := verifyReplayVersion(root, reg, bound, 1)
	if err != nil {
		return nil, err
	}
	checks := make(map[EditionKey]*BoundCheck, len(selections))
	for key, selection := range selections {
		checks[key] = selection.check
	}
	return checks, nil
}

func verifyReplayVersion(root string, reg *registry.Registry, bound map[string]string, version int) (map[EditionKey]*replayedSelection, error) {
	selections, err := verifyReplay(root, reg, selectionReader(root, reg, bound), version)
	if err != nil {
		return nil, fmt.Errorf("OCR snapshot integrity: %w", err)
	}
	return selections, nil
}

func verifyReplay(root string, reg *registry.Registry, sealed sealedFileReader, version int) (map[EditionKey]*replayedSelection, error) {
	if reg == nil {
		return nil, errors.New("missing registry")
	}
	data, err := sealed.read("ocr/selection.jsonl", maxSelectionBytes)
	if err != nil {
		return nil, err
	}
	rows, err := decodeSelection(data, version)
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
	checks := make(map[EditionKey]*replayedSelection)
	source := sealedBundleSource{root: root, sealed: &sealed}
	for i, row := range rows {
		f := editions[i]
		if _, err = registryCheckers(f.OCR); err != nil {
			return nil, err
		}
		if _, _, err = encodeVisionRecipeID(f.OCR.VisionRecipe); err != nil {
			return nil, err
		}
		file, err := f.SelectedOCRSource(reg.ParserTable)
		if err != nil {
			return nil, err
		}
		if row.Code != f.Code || row.Version != f.Version || row.PDFSHA256 != file.SHA256 {
			return nil, errors.New("selection identity mismatch")
		}
		if row.Correction != nil && f.OCR.SchemaVersion != 3 {
			return nil, errors.New("correction selected without opt-in")
		}
		var v visionManifest
		var c checkManifest
		if row.Checker.Status == "verified" {
			path, e := source.path("check", *row.Checker.ManifestSHA256)
			if e != nil {
				return nil, e
			}
			b, e := sealed.readPath(filepath.Join(path, "manifest.json"), maxBundleManifestBytes)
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
			matched, matchErr := sealedCheckerMatches(f, c.VisionManifestSHA256, c, reg.OCRProviderTerms)
			if matchErr != nil {
				return nil, matchErr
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
		b, e := sealed.readPath(filepath.Join(path, "manifest.json"), maxBundleManifestBytes)
		if e != nil {
			return nil, e
		}
		v, e = decodeVisionManifest(b)
		if e != nil || hashLine(b) != visionDigest {
			return nil, errors.New("vision manifest mismatch")
		}
		visionTerms, _ := captureTerm(reg.OCRProviderTerms, f.OCR.VisionTerms, "google-vision")
		if v.Code != row.Code || v.Version != row.Version || v.PDFSHA256 != row.PDFSHA256 || v.TermsID != f.OCR.VisionTerms || v.TermsSHA256 != visionTerms || !visionRecipeMatches(f.OCR.VisionRecipe, v.Recipe) {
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
		key := EditionKey{Code: row.Code, Version: row.Version}
		if row.Checker.Status == "verified" {
			check, e := proofCheckFromSource(source, layout, visionDigest, *row.Checker.ManifestSHA256, verified, sealedApprovalReader(sealed), reg.OCRProviderTerms)
			if e != nil {
				return nil, e
			}
			checks[key] = &replayedSelection{check: check}
		}
		if row.Correction != nil {
			check, corrected, e := verifySealedCorrection(source, f, *row.Correction, visionDigest, verified, reg.OCRProviderTerms)
			if e != nil {
				return nil, e
			}
			checks[key] = &replayedSelection{check: check, pages: corrected.pages, pagesSHA256: corrected.manifest.PagesSHA256}
		}
	}
	return checks, nil
}
