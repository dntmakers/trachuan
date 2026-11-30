package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

type AgentImportResult struct {
	Key          string
	Verdict      string
	Pages        int
	Findings     int
	DroppedEqual int
}

func importAgentVerified(l *ledger, run, visionKey string, vision bundleContents, terms string, start, end time.Time, now func() time.Time) (AgentImportResult, error) {
	var output AgentImportResult
	if !validHex(run, 32) {
		return output, errors.New("invalid agent run")
	}
	if err := rejectAgentRecovery(l, run); err != nil {
		return output, err
	}
	recipeBytes, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		return output, err
	}
	batchesBytes, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
	if err != nil {
		return output, err
	}
	root := filepath.Join(l.work, "ocr", "agent", run)
	replies, receiptsRaw, err := readAgentExport(root, batchesBytes, vision)
	if err != nil {
		return output, err
	}
	receipts, model, err := validateAgentReceipts(receiptsRaw, replies, start, end)
	if err != nil {
		return output, err
	}
	key, err := (agentCheckerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: terms, ModelID: model}).digest()
	if err != nil {
		return output, err
	}
	for _, r := range l.records {
		if r.Kind == "agent_check" && r.CheckKey == key {
			return output, errors.New("agent check already completed")
		}
	}
	var parsed agentBatches
	if json.Unmarshal(batchesBytes, &parsed) != nil {
		return output, errors.New("invalid agent batches")
	}
	pages := make([]Page, len(vision.Pages))
	for i, p := range vision.Pages {
		pages[i] = Page{Text: p.Text}
	}
	result, err := mergeAgentReplies(parsed.Batches, replies, pages)
	if err != nil {
		return output, err
	}
	refs := make([]fileReference, len(replies))
	for i, reply := range replies {
		refs[i] = fileReference{SHA256: hashLine(reply), Size: int64(len(reply))}
	}
	evidence := agentEvidence{SchemaVersion: 1, RunID: run, CheckKey: key, InputSHA256: vision.InputSHA256, ModelID: model, BatchesSHA256: hashLine(batchesBytes), Receipts: receipts, Replies: refs, Result: result}
	evidenceBytes, err := encodeAgentEvidence(evidence)
	if err != nil {
		return output, err
	}
	record := ledgerRecord{Kind: "agent_check", AgentRunID: run, CheckKey: key, ModelID: model, TermsID: agentTermsID, TermsDigest: terms, Evidence: hashLine(evidenceBytes), At: now().UTC().Format(time.RFC3339Nano)}
	if err = l.checkAppendBatch([]ledgerRecord{record}); err != nil {
		return output, err
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return output, err
	}
	members := map[string][]byte{"check.json": evidenceBytes, "batches.json": batchesBytes}
	for i, reply := range replies {
		members["replies/"+strconv.Itoa(i+1)+".json"] = reply
	}
	currentVision, err := readBundle(l.work, "vision", visionKey)
	if err != nil || !bytes.Equal(currentVision.Manifest, vision.Manifest) || currentVision.InputSHA256 != vision.InputSHA256 {
		return output, errors.New("vision bundle changed")
	}
	if err = seq.publishBundle("agent-results", run, members); err != nil {
		return output, err
	}
	if err = seq.appendAgentCheck(run, key, model, agentTermsID, terms, record.Evidence, record.At); err != nil {
		return output, err
	}
	prefix := ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: l.head}
	batchRef := fileReference{SHA256: hashLine(batchesBytes), Size: int64(len(batchesBytes))}
	manifest := checkManifest{SchemaVersion: 2, Code: vision.Vision.Code, Version: vision.Vision.Version, PDFSHA256: vision.Vision.PDFSHA256, VisionManifestSHA256: hashLine(vision.Manifest), Recipe: fileReference{SHA256: hashLine(recipeBytes), Size: int64(len(recipeBytes))}, TermsID: agentTermsID, TermsSHA256: terms, Ledger: prefix, Evidence: fileReference{SHA256: hashLine(evidenceBytes), Size: int64(len(evidenceBytes))}, Batches: &batchRef, Replies: refs}
	manifestBytes, digest, err := encodeCheckManifest(manifest)
	if err != nil {
		return output, err
	}
	members["manifest.json"], members["recipe.json"] = manifestBytes, recipeBytes
	if err = seq.publishBundle("check", key, members); err != nil {
		return output, err
	}
	if err = publishReviewQueue(l, newBoundCheck(manifest, digest, &result)); err != nil {
		return output, err
	}
	if err = removeAgentExport(seq, run, batchesBytes, vision, replies, receiptsRaw); err != nil {
		return output, err
	}
	return AgentImportResult{Key: key, Verdict: result.Verdict, Pages: len(pages), Findings: len(result.Findings), DroppedEqual: result.DroppedEqual}, nil
}

func rejectAgentRecovery(l *ledger, run string) error {
	for _, record := range l.records {
		if record.Kind == "agent_check" && record.AgentRunID == run {
			return errors.New("agent run requires recovery")
		}
	}
	_, err := os.Lstat(filepath.Join(l.work, "ocr", "agent-results", run))
	if err == nil {
		return errors.New("agent evidence requires recovery")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func removeAgentExport(seq *ledgerSequence, run string, batches []byte, vision bundleContents, replies [][]byte, receipts []byte) error {
	parentPath := filepath.Join(seq.ledger.work, "ocr", "agent")
	parent, err := releaseverify.OpenPrivateDirectory(parentPath)
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	shape := agentStageShape()
	shape.files["receipts.jsonl"] = true
	shape.limits["receipts.jsonl"] = 63 * 2048
	snapshot, err := inspectStageNode(parent, seq.ledger.file, seq.bundleDevice, run, "", shape)
	if err != nil {
		return err
	}
	current, currentReceipts, err := readAgentExport(filepath.Join(parentPath, run), batches, vision)
	if err != nil {
		return err
	}
	if len(current) != len(replies) || !bytes.Equal(currentReceipts, receipts) {
		return errors.New("agent export changed")
	}
	for i := range current {
		if !bytes.Equal(current[i], replies[i]) {
			return errors.New("agent reply changed")
		}
	}
	if err = verifyDirectoryIdentity(parentPath, parent); err != nil {
		return err
	}
	if err = seq.ledger.lock.verify(); err != nil {
		return err
	}
	if err = snapshot.remove(parent); err != nil {
		return err
	}
	return syncDirectory(parent)
}
