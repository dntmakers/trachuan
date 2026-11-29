package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func proofCheck(l *ledger, visionKey, checkKey string, terms map[string]registry.OCRTerms) (*boundCheck, error) {
	if l == nil || l.lock == nil || l.failed {
		return nil, errors.New("invalid OCR ledger")
	}
	visionPath, err := bundleLocation(l.work, "vision", visionKey)
	if err != nil {
		return nil, err
	}
	vision, err := readCheckerInput(visionPath, true)
	if err != nil {
		return nil, err
	}
	check, err := readBundle(l.work, "check", checkKey)
	if err != nil {
		return nil, err
	}
	v, m := vision.Vision, check.Check
	visionRecipe, visionDigest, err := encodeVisionRecipe()
	if err != nil || v.Recipe.SHA256 != visionDigest || v.Recipe.Size != int64(len(visionRecipe)) {
		return nil, errors.New("invalid vision recipe binding")
	}
	checkerRecipe, checkerDigest, err := encodeCheckerRecipe()
	if err != nil || m.Recipe.SHA256 != checkerDigest || m.Recipe.Size != int64(len(checkerRecipe)) {
		return nil, errors.New("invalid checker recipe binding")
	}
	vKey, err := (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil || vKey != visionKey || m.Code != v.Code || m.Version != v.Version || m.PDFSHA256 != v.PDFSHA256 || m.VisionManifestSHA256 != hashLine(vision.Manifest) {
		return nil, errors.New("checker Vision binding mismatch")
	}
	key, err := (checkerKey{VisionManifest: m.VisionManifestSHA256, Recipe: m.Recipe.SHA256, Terms: m.TermsSHA256}).digest()
	if err != nil || key != checkKey {
		return nil, errors.New("checker key mismatch")
	}
	records, err := proofPrefix(l, m.Ledger, "check", key)
	if err != nil {
		return nil, err
	}
	if err = proofApprovals(records, "check", key, m.Code, m.Version, m.PDFSHA256, m.TermsID, m.TermsSHA256, terms); err != nil {
		return nil, err
	}
	input, err := proofInputDigest(l.work, visionKey, vision)
	if err != nil {
		return nil, err
	}
	attempts, err := replayLedger(records)
	if err != nil {
		return nil, err
	}
	var success *ledgerAttempt
	for _, attempt := range attempts {
		a := attempt
		r := a.record
		if r.Kind != "claude" || r.CheckKey != key || a.superseded || a.state != stateSucceeded {
			continue
		}
		if success != nil || r.Code != m.Code || r.Version != m.Version || r.PDF != m.PDFSHA256 || r.TermsID != m.TermsID || r.TermsDigest != m.TermsSHA256 || r.InputDigest != input || a.evidence != m.Evidence.SHA256 {
			return nil, errors.New("checker proof mismatch")
		}
		success = &a
	}
	if success == nil {
		return nil, errors.New("checker success missing")
	}
	path, err := bundleLocation(l.work, "check", checkKey)
	if err != nil {
		return nil, err
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	var evidenceBytes []byte
	if err = verifyBundleMember(dir, "check.json", m.Evidence, 16*1024*1024, func(r io.Reader) error { var e error; evidenceBytes, e = io.ReadAll(r); return e }); err != nil {
		return nil, err
	}
	var evidence checkEvidence
	if json.Unmarshal(evidenceBytes, &evidence) != nil {
		return nil, errors.New("invalid checker evidence")
	}
	canonical, err := json.Marshal(evidence)
	if err != nil || !bytes.Equal(canonical, evidenceBytes) || !validEvidenceRecord(evidence, success.record) || evidence.Result == nil || evidence.Failure != "" {
		return nil, errors.New("invalid checker evidence")
	}
	terminal := false
	for _, r := range records {
		if r.Kind == "complete" && r.ID == success.record.ID {
			terminal = r.Input == evidence.Usage.Input && r.Output == evidence.Usage.Output && r.Evidence == m.Evidence.SHA256 && r.Failure == ""
		}
	}
	if !terminal {
		return nil, errors.New("checker reconciliation mismatch")
	}
	pages := make([]Page, len(vision.Pages))
	for i, row := range vision.Pages {
		pages[i] = Page{Text: row.Text}
	}
	if err = validateStoredCheck(*evidence.Result, pages); err != nil {
		return nil, err
	}
	return newBoundCheck(m, hashLine(check.Manifest), evidence.Result), nil
}
