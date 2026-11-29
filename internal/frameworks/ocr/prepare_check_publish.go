package ocr

import (
	"errors"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func buildCheckFiles(l *ledger, vision bundleContents, cap registry.OCRCap, key checkerKey, id string, terms map[string]registry.OCRTerms) (map[string][]byte, error) {
	keyDigest, err := key.digest()
	if err != nil {
		return nil, err
	}
	recipe, digest, err := encodeCheckerRecipe()
	if err != nil || digest != key.Recipe || hashLine(vision.Manifest) != key.VisionManifest {
		return nil, errors.New("invalid checker recipe or Vision binding")
	}
	attempts, err := l.attempts()
	if err != nil {
		return nil, err
	}
	a, ok := attempts[id]
	if !ok || a.record.Kind != "claude" || a.superseded || a.state != stateSucceeded || !a.finished || a.record.Code != cap.Code || a.record.Version != cap.Version || a.record.PDF != cap.SourceSHA256 || a.record.CheckKey != keyDigest || a.record.TermsID != claudeTermsID || a.record.TermsDigest != key.Terms || a.record.InputDigest != vision.InputSHA256 {
		return nil, errors.New("checker evidence binding mismatch")
	}
	evidence, evidenceHash, err := readCheckEvidence(l.work, a.record)
	if err != nil {
		return nil, err
	}
	if evidenceHash != a.evidence || evidence.Result == nil || evidence.Failure != "" {
		return nil, errors.New("checker evidence mismatch")
	}
	cost, err := checkerCost(evidence.Usage.Input, evidence.Usage.Output)
	if err != nil || cost != a.cost || cost > claudeReservation {
		return nil, errors.New("checker evidence cost mismatch")
	}
	data, err := readOCRPrivateFile(filepath.Join(l.work, "ocr", "calls", id+".json"), 16*1024*1024)
	if err != nil {
		return nil, err
	}
	if hashLine(data) != evidenceHash {
		return nil, errors.New("checker evidence changed")
	}
	pages := make([]Page, len(vision.Pages))
	for i, row := range vision.Pages {
		pages[i].Text = row.Text
	}
	if err = validateStoredCheck(*evidence.Result, pages); err != nil {
		return nil, err
	}
	prefix := ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: l.head}
	records, err := proofPrefix(l, prefix, "check", keyDigest)
	if err != nil {
		return nil, err
	}
	if err = proofApprovals(records, "check", keyDigest, cap.Code, cap.Version, cap.SourceSHA256, claudeTermsID, key.Terms, terms); err != nil {
		return nil, err
	}
	terminal := false
	for _, r := range records {
		if r.Kind == "complete" && r.ID == id {
			terminal = r.Input == evidence.Usage.Input && r.Output == evidence.Usage.Output && r.Evidence == evidenceHash && r.Failure == ""
		}
	}
	if !terminal {
		return nil, errors.New("checker reconciliation mismatch")
	}
	ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
	manifest := checkManifest{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256, VisionManifestSHA256: key.VisionManifest, Recipe: ref(recipe), TermsID: claudeTermsID, TermsSHA256: key.Terms, Ledger: prefix, Evidence: ref(data)}
	manifestBytes, _, err := encodeCheckManifest(manifest)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": data}, nil
}
