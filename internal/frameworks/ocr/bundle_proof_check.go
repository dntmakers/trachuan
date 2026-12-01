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
	source := liveBundleSource{root: l.work}
	visionPath, err := source.path("check-input", visionKey)
	if err != nil {
		return nil, err
	}
	vision, err := readCheckerInput(visionPath, true)
	if err != nil {
		return nil, err
	}
	path, err := source.path("check", checkKey)
	if record := agentCompletion(l, checkKey); record != nil {
		path, err = agentBundlePath(l, *record)
	}
	if err != nil {
		return nil, err
	}
	check, err := readBundleDirectory(path, "check")
	if err != nil {
		return nil, err
	}
	prefix, err := proofPrefix(l, check.Check.Ledger, "check", checkKey)
	if err != nil {
		return nil, err
	}
	return proofCheckRecords(vision, check, visionPath, path, visionKey, checkKey, terms, prefix, nil)
}

func proofCheckFromSource(source proofBundleSource, layout, visionDigest, checkDigest string, verified *verifiedRecords, approvals approvalReader, terms map[string]registry.OCRTerms) (*boundCheck, error) {
	if verified == nil {
		return nil, errors.New("invalid verified ledger")
	}
	if layout != "vision" && layout != "check-input" {
		return nil, errors.New("invalid sealed checker input layout")
	}
	visionPath, err := source.path(layout, visionDigest)
	if err != nil {
		return nil, err
	}
	liveLayout := layout == "vision"
	var sealed *sealedFileReader
	if s, ok := source.(sealedBundleSource); ok {
		sealed = s.sealed
	}
	vision, err := readCheckerInputWith(visionPath, liveLayout, sealed)
	if err != nil {
		return nil, err
	}
	path, err := source.path("check", checkDigest)
	if err != nil {
		return nil, err
	}
	check, err := readBundleDirectoryWith(path, "check", sealed)
	if err != nil {
		return nil, err
	}
	if hashLine(vision.Manifest) != visionDigest || hashLine(check.Manifest) != checkDigest {
		return nil, errors.New("sealed manifest digest mismatch")
	}
	v, m := vision.Vision, check.Check
	visionKey, err := (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil {
		return nil, err
	}
	checkKey, err := (checkerKey{VisionManifest: m.VisionManifestSHA256, Recipe: m.Recipe.SHA256, Terms: m.TermsSHA256}).digest()
	if m.SchemaVersion == 2 {
		if m.Ledger.Sequence < 0 || m.Ledger.Sequence >= int64(len(verified.records)) {
			return nil, errors.New("invalid agent prefix")
		}
		checkKey = verified.records[m.Ledger.Sequence].CheckKey
	}
	if err != nil {
		return nil, err
	}
	prefix, err := proofRecordsPrefix(verified, m.Ledger, "check", checkKey)
	if err != nil {
		return nil, err
	}
	if m.SchemaVersion == 2 {
		for _, r := range verified.records[m.Ledger.Sequence+1:] {
			if r.Kind == "agent_check" && r.CheckKey == checkKey {
				return nil, errors.New("duplicate agent completion")
			}
		}
	}
	if err = verifyOverrunRecords(approvals, prefix.records); err != nil {
		return nil, err
	}
	return proofCheckRecords(vision, check, visionPath, path, visionKey, checkKey, terms, prefix, sealed)
}

func proofCheckRecords(vision, check bundleContents, visionPath, path, visionKey, checkKey string, terms map[string]registry.OCRTerms, prefix *verifiedPrefix, sealed *sealedFileReader) (*boundCheck, error) {
	v, m := vision.Vision, check.Check
	if m.SchemaVersion == 2 {
		evidenceRoot := ""
		if sealed == nil {
			evidenceRoot = filepath.Dir(filepath.Dir(visionPath))
		}
		return proofAgentCheck(vision, check, path, visionKey, checkKey, terms, prefix, sealed, evidenceRoot)
	}
	visionRecipe, visionDigest, err := encodeVisionRecipe()
	if err != nil || v.Recipe.SHA256 != visionDigest || v.Recipe.Size != int64(len(visionRecipe)) {
		return nil, errors.New("invalid vision recipe binding")
	}
	checkerRecipe, checkerDigest, err := encodeCheckerRecipe()
	provider := "claude"
	if m.TermsID == openAITermsID {
		checkerRecipe, checkerDigest, err = encodeOpenAICheckerRecipe()
		provider = "openai"
	}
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
	if prefix == nil || prefix.reference != m.Ledger || prefix.kind != "check" || prefix.key != key {
		return nil, errors.New("invalid verified prefix")
	}
	records := prefix.records
	if err = proofApprovals(records, "check", key, m.Code, m.Version, m.PDFSHA256, m.TermsID, m.TermsSHA256, terms); err != nil {
		return nil, err
	}
	input := vision.InputSHA256
	attempts, err := replayLedger(records)
	if err != nil {
		return nil, err
	}
	var success *ledgerAttempt
	for _, attempt := range attempts {
		a := attempt
		r := a.record
		if r.CheckKey != key || (r.Kind != "claude" && r.Kind != "openai") {
			continue
		}
		if r.Kind != provider || r.TermsID != m.TermsID || r.TermsDigest != m.TermsSHA256 {
			return nil, errors.New("checker proof mismatch")
		}
		if a.superseded || a.state != stateSucceeded {
			continue
		}
		if success != nil || r.Code != m.Code || r.Version != m.Version || r.PDF != m.PDFSHA256 || r.InputDigest != input || a.evidence != m.Evidence.SHA256 {
			return nil, errors.New("checker proof mismatch")
		}
		success = &a
	}
	if success == nil {
		return nil, errors.New("checker success missing")
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	var evidenceBytes []byte
	if err = verifySourceMember(sealed, dir, path, "check.json", m.Evidence, 16*1024*1024, func(r io.Reader) error { var e error; evidenceBytes, e = io.ReadAll(r); return e }); err != nil {
		return nil, err
	}
	var result *validatedCheck
	terminal := false
	if provider == "openai" {
		boundKey := checkerKey{VisionManifest: m.VisionManifestSHA256, Recipe: m.Recipe.SHA256, Terms: m.TermsSHA256}
		if err = proofOpenAIDebit(vision, visionPath, sealed, boundKey, success.record); err != nil {
			return nil, err
		}
		evidence, evidenceErr := decodeOpenAIEvidence(evidenceBytes, success.record)
		if evidenceErr != nil || evidence.Result == nil || evidence.Usage == nil || evidence.Failure != "" {
			return nil, errors.New("invalid checker evidence")
		}
		result = evidence.Result
		for _, r := range records {
			if r.Kind == "complete" && r.ID == success.record.ID {
				terminal = r.Usage != nil && *r.Usage == *evidence.Usage && r.Evidence == m.Evidence.SHA256 && r.Failure == ""
			}
		}
	} else {
		var evidence checkEvidence
		if json.Unmarshal(evidenceBytes, &evidence) != nil {
			return nil, errors.New("invalid checker evidence")
		}
		canonical, encodeErr := json.Marshal(evidence)
		if encodeErr != nil || !bytes.Equal(canonical, evidenceBytes) || !validEvidenceRecord(evidence, success.record) || evidence.Result == nil || evidence.Failure != "" {
			return nil, errors.New("invalid checker evidence")
		}
		result = evidence.Result
		for _, r := range records {
			if r.Kind == "complete" && r.ID == success.record.ID {
				terminal = r.Input == evidence.Usage.Input && r.Output == evidence.Usage.Output && r.Evidence == m.Evidence.SHA256 && r.Failure == ""
			}
		}
	}
	if !terminal {
		return nil, errors.New("checker reconciliation mismatch")
	}
	pages := make([]Page, len(vision.Pages))
	for i, row := range vision.Pages {
		pages[i] = Page{Text: row.Text}
	}
	if err = validateStoredCheck(*result, pages); err != nil {
		return nil, err
	}
	return newBoundCheck(m, hashLine(check.Manifest), result), nil
}
