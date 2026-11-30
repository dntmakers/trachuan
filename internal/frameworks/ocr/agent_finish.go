package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

func finishAgentBundle(l *ledger, seq *ledgerSequence, vision bundleContents, evidence agentEvidence, evidenceBytes, batches []byte, replies [][]byte, record ledgerRecord) error {
	if record.Sequence >= uint64(len(l.records)) || l.records[record.Sequence] != record || record.Kind != "agent_check" || record.AgentRunID != evidence.RunID || record.CheckKey != evidence.CheckKey || record.ModelID != evidence.ModelID || record.TermsID != agentTermsID || record.Evidence != hashLine(evidenceBytes) {
		return errors.New("agent record mismatch")
	}
	rawRecord, err := json.Marshal(record)
	if err != nil {
		return err
	}
	recipe, _, err := encodeAgentCheckerRecipe()
	if err != nil {
		return err
	}
	batchRef := fileReference{SHA256: hashLine(batches), Size: int64(len(batches))}
	manifest := checkManifest{SchemaVersion: 2, Code: vision.Vision.Code, Version: vision.Vision.Version, PDFSHA256: vision.Vision.PDFSHA256, VisionManifestSHA256: hashLine(vision.Manifest), Recipe: fileReference{SHA256: hashLine(recipe), Size: int64(len(recipe))}, TermsID: record.TermsID, TermsSHA256: record.TermsDigest, Ledger: ledgerPrefix{LedgerID: l.id, Sequence: int64(record.Sequence), SHA256: hashLine(rawRecord)}, Evidence: fileReference{SHA256: hashLine(evidenceBytes), Size: int64(len(evidenceBytes))}, Batches: &batchRef, Replies: evidence.Replies}
	manifestBytes, digest, err := encodeCheckManifest(manifest)
	if err != nil {
		return err
	}
	path := filepath.Join(l.work, "ocr", "check", evidence.CheckKey)
	_, err = os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		files := map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": evidenceBytes, "batches.json": batches}
		for i, reply := range replies {
			files["replies/"+strconv.Itoa(i+1)+".json"] = reply
		}
		if err = seq.publishBundle("check", evidence.CheckKey, files); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		existing, e := readBundle(l.work, "check", evidence.CheckKey)
		if e != nil || !bytes.Equal(existing.Manifest, manifestBytes) {
			return errors.New("agent check bundle differs")
		}
	}
	parent, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return err
	}
	err = syncDirectory(parent)
	closeErr := parent.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return publishReviewQueue(l, newBoundCheck(manifest, digest, &evidence.Result))
}
