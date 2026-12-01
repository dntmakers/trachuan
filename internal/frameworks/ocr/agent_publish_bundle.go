package ocr

import (
	"encoding/json"
	"errors"
	"strconv"
)

func prepareAgentBundle(l *ledger, check readingCheck, evidence agentEvidence, evidenceBytes, batches []byte, replies [][]byte, record ledgerRecord) (map[string][]byte, *boundCheck, error) {
	reading := check.reading
	corrected := ""
	if reading.operation == "corrected_check" {
		corrected = reading.manifest
	}
	if record.RunID != l.runID || record.Previous != l.head || record.Sequence != uint64(len(l.records)) || record.Kind != "agent_check" || record.AgentRunID != evidence.RunID || record.CheckKey != evidence.CheckKey || record.ModelID != evidence.ModelID || record.TermsID != check.termsID || record.TermsDigest != check.terms || record.CorrectedManifestSHA256 != corrected || record.Evidence != hashLine(evidenceBytes) {
		return nil, nil, errors.New("agent record mismatch")
	}
	rawRecord, err := json.Marshal(record)
	if err != nil {
		return nil, nil, err
	}
	recipe, digest, err := encodeAgentCheckerRecipe()
	version := 2
	if corrected != "" {
		recipe, digest, err = encodeCorrectedCheckRecipe()
		version = 3
	}
	if err != nil {
		return nil, nil, err
	}
	if digest != check.recipeDigest {
		return nil, nil, errors.New("agent recipe mismatch")
	}
	batchRef := fileReference{SHA256: hashLine(batches), Size: int64(len(batches))}
	manifest := checkManifest{SchemaVersion: version, Code: reading.code, Version: reading.version, PDFSHA256: reading.pdf, Recipe: fileReference{SHA256: digest, Size: int64(len(recipe))}, TermsID: record.TermsID, TermsSHA256: record.TermsDigest, Ledger: ledgerPrefix{LedgerID: l.id, Sequence: int64(record.Sequence), SHA256: hashLine(rawRecord)}, Evidence: fileReference{SHA256: hashLine(evidenceBytes), Size: int64(len(evidenceBytes))}, Batches: &batchRef, Replies: evidence.Replies}
	if corrected != "" {
		manifest.CorrectedManifestSHA256 = corrected
	} else {
		manifest.VisionManifestSHA256 = reading.manifest
	}
	manifestBytes, manifestDigest, err := encodeCheckManifest(manifest)
	if err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": evidenceBytes, "batches.json": batches}
	for i, reply := range replies {
		files["replies/"+strconv.Itoa(i+1)+".json"] = reply
	}
	return files, newBoundCheck(manifest, manifestDigest, &evidence.Result), nil
}
