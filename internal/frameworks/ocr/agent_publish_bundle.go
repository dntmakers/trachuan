package ocr

import (
	"encoding/json"
	"errors"
	"strconv"
)

func prepareAgentBundle(l *ledger, vision bundleContents, evidence agentEvidence, evidenceBytes, batches []byte, replies [][]byte, record ledgerRecord) (map[string][]byte, *boundCheck, error) {
	if record.RunID != l.runID || record.Previous != l.head || record.Sequence != uint64(len(l.records)) || record.Kind != "agent_check" || record.AgentRunID != evidence.RunID || record.CheckKey != evidence.CheckKey || record.ModelID != evidence.ModelID || record.TermsID != agentTermsID || record.Evidence != hashLine(evidenceBytes) {
		return nil, nil, errors.New("agent record mismatch")
	}
	rawRecord, err := json.Marshal(record)
	if err != nil {
		return nil, nil, err
	}
	recipe, _, err := encodeAgentCheckerRecipe()
	if err != nil {
		return nil, nil, err
	}
	batchRef := fileReference{SHA256: hashLine(batches), Size: int64(len(batches))}
	manifest := checkManifest{SchemaVersion: 2, Code: vision.Vision.Code, Version: vision.Vision.Version, PDFSHA256: vision.Vision.PDFSHA256, VisionManifestSHA256: hashLine(vision.Manifest), Recipe: fileReference{SHA256: hashLine(recipe), Size: int64(len(recipe))}, TermsID: record.TermsID, TermsSHA256: record.TermsDigest, Ledger: ledgerPrefix{LedgerID: l.id, Sequence: int64(record.Sequence), SHA256: hashLine(rawRecord)}, Evidence: fileReference{SHA256: hashLine(evidenceBytes), Size: int64(len(evidenceBytes))}, Batches: &batchRef, Replies: evidence.Replies}
	manifestBytes, digest, err := encodeCheckManifest(manifest)
	if err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": evidenceBytes, "batches.json": batches}
	for i, reply := range replies {
		files["replies/"+strconv.Itoa(i+1)+".json"] = reply
	}
	return files, newBoundCheck(manifest, digest, &evidence.Result), nil
}
