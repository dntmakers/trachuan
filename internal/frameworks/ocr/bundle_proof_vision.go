package ocr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func verifyVisionBundle(l *ledger, key string, terms map[string]registry.OCRTerms) error {
	if l == nil || l.lock == nil || l.failed {
		return errors.New("invalid OCR ledger")
	}
	bundle, err := readBundle(l.work, "vision", key)
	if err != nil {
		return err
	}
	manifest := bundle.Vision
	actual, err := (visionBundleKey{Code: manifest.Code, Version: manifest.Version, PDF: manifest.PDFSHA256, Recipe: manifest.Recipe.SHA256, Terms: manifest.TermsSHA256}).digest()
	if err != nil || actual != key {
		return errors.New("vision key mismatch")
	}
	return proofVision(l, manifest, bundle.Pages, terms)
}

func proofVision(l *ledger, manifest visionManifest, rows []bundlePage, terms map[string]registry.OCRTerms) error {
	if _, _, err := encodeVisionManifest(manifest); err != nil {
		return err
	}
	recipe, recipeDigest, err := encodeVisionRecipe()
	if err != nil || manifest.Recipe.SHA256 != recipeDigest || manifest.Recipe.Size != int64(len(recipe)) {
		return errors.New("invalid vision recipe binding")
	}
	pageHash := sha256.New()
	var pageSize int64
	nonempty := false
	for i, row := range rows {
		if row.Page != i+1 || len(row.Text) > maxPageTextBytes || !utf8.ValidString(row.Text) || !validHex(row.ImageSHA256, 64) {
			return errors.New("invalid Vision page")
		}
		data, marshalErr := json.Marshal(row)
		if marshalErr != nil || !validBundleJSON(data) {
			return errors.New("invalid Vision page")
		}
		_, _ = pageHash.Write(data)
		_, _ = pageHash.Write([]byte{'\n'})
		pageSize += int64(len(data) + 1)
		nonempty = nonempty || hasPageReading(row.Text)
	}
	if !nonempty || hex.EncodeToString(pageHash.Sum(nil)) != manifest.Pages.SHA256 || pageSize != manifest.Pages.Size {
		return errors.New("vision pages reference mismatch")
	}
	if validationErr := validateBundlePageImages(rows, manifest); validationErr != nil {
		return validationErr
	}
	key, err := (visionBundleKey{Code: manifest.Code, Version: manifest.Version, PDF: manifest.PDFSHA256, Recipe: manifest.Recipe.SHA256, Terms: manifest.TermsSHA256}).digest()
	if err != nil {
		return err
	}
	records, err := proofPrefix(l, manifest.Ledger, "vision", key)
	if err != nil {
		return err
	}
	if err = proofApprovals(records, "vision", key, manifest.Code, manifest.Version, manifest.PDFSHA256, manifest.TermsID, manifest.TermsSHA256, terms); err != nil {
		return err
	}
	attempts, err := replayLedger(records)
	if err != nil {
		return err
	}
	successes := make([]int, len(rows))
	for _, a := range attempts {
		r := a.record
		if r.Kind != "vision" || r.Bundle != key || a.superseded || a.state != stateSucceeded {
			continue
		}
		if r.Code != manifest.Code || r.Version != manifest.Version || r.PDF != manifest.PDFSHA256 || r.TermsID != manifest.TermsID || r.TermsDigest != manifest.TermsSHA256 || r.Page < 1 || r.Page > len(rows) {
			return errors.New("vision proof identity mismatch")
		}
		row := rows[r.Page-1]
		if r.Image != row.ImageSHA256 {
			return errors.New("vision proof image mismatch")
		}
		data, e := json.Marshal(pageReading{Bundle: key, Page: r.Page, Image: r.Image, Attempt: r.ID, Text: row.Text})
		if e != nil || hashLine(data) != a.reading || a.pageEvidence != a.reading {
			return errors.New("vision proof reading mismatch")
		}
		successes[r.Page-1]++
	}
	for _, n := range successes {
		if n != 1 {
			return errors.New("vision proof missing success")
		}
	}
	return nil
}
