package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"

	"danny.vn/trachuan/internal/releaseverify"
)

type AgentImportResult struct {
	Key          string
	Verdict      string
	Pages        int
	Findings     int
	DroppedEqual int
}

func importAgentVerified(l *ledger, run, visionKey string, vision bundleContents, terms string, start, end time.Time, now func() time.Time, verified ...func()) (AgentImportResult, error) {
	return importAgentVerifiedWithState(l, run, visionKey, vision, terms, start, end, now, nil, verified...)
}

func importAgentVerifiedWithState(l *ledger, run, visionKey string, vision bundleContents, terms string, start, end time.Time, now func() time.Time, state *verifiedAgentState, verified ...func()) (AgentImportResult, error) {
	var output AgentImportResult
	if !validHex(run, 32) {
		return output, errors.New("invalid agent run")
	}
	if err := rejectUsedAgentRun(l, run); err != nil {
		return output, err
	}
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		return output, err
	}
	batchesBytes, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
	if err != nil {
		return output, err
	}
	root := filepath.Join(l.work, "ocr", "agent", run)
	replies, receiptsRaw, readErr := readAgentExport(root, batchesBytes, vision)
	if readErr != nil && agentFailedBatches(readErr) == nil {
		return output, readErr
	}
	receipts, model, receiptErr := validateAgentReceipts(receiptsRaw, replies, start, end)
	var parsed agentBatches
	if json.Unmarshal(batchesBytes, &parsed) != nil {
		return output, errors.New("invalid agent batches")
	}
	pages := make([]Page, len(vision.Pages))
	for i, page := range vision.Pages {
		pages[i] = Page{Text: page.Text}
	}
	_, replyErr := mergeAgentReplies(parsed.Batches, replies, pages)
	if err = errors.Join(readErr, receiptErr, replyErr); err != nil {
		return output, err
	}
	if len(verified) > 1 {
		return output, errors.New("invalid batch verification callback")
	}
	if len(verified) == 1 && verified[0] != nil {
		verified[0]()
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
	evidence, evidenceBytes, err := recomputeAgentEvidence(run, vision, terms, batchesBytes, replies, receipts, start, end)
	if err != nil {
		return output, err
	}
	result := evidence.Result
	record := ledgerRecord{Kind: "agent_check", AgentRunID: run, CheckKey: key, ModelID: model, TermsID: agentTermsID, TermsDigest: terms, Evidence: hashLine(evidenceBytes), At: now().UTC().Format(time.RFC3339Nano)}
	if err = l.checkAppendBatch([]ledgerRecord{record}); err != nil {
		return output, err
	}
	record.RunID, record.Previous, record.Sequence = l.runID, l.head, uint64(len(l.records))
	bundleFiles, bound, err := prepareAgentBundle(l, vision, evidence, evidenceBytes, batchesBytes, replies, record)
	if err != nil {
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
	evidenceDir, err := inspectPublishedAgent(seq, filepath.Join(l.work, "ocr", "agent-results"), run, agentEvidenceStageShape(), members)
	if err != nil {
		return output, err
	}
	defer func() { _ = evidenceDir.parent.Close() }()
	if err = seq.publishAgentCheckBundle(run, key, bundleFiles); err != nil {
		return output, err
	}
	bundleDir, err := inspectPublishedAgent(seq, filepath.Join(l.work, "ocr", "agent-bundles", "vision_check", key), run, bundleStageShape(), bundleFiles)
	if err != nil {
		return output, err
	}
	defer func() { _ = bundleDir.parent.Close() }()
	if err = seq.syncAgentAncestors(key); err != nil {
		return output, err
	}
	if err = errors.Join(evidenceDir.verify(), bundleDir.verify()); err != nil {
		return output, err
	}
	if err = seq.append(record); err != nil {
		return output, err
	}
	output = AgentImportResult{Key: key, Verdict: result.Verdict, Pages: len(vision.Pages), Findings: len(result.Findings), DroppedEqual: result.DroppedEqual}
	if state != nil && state.identityVerified {
		state.committed = true
		if _, err = finishAgentImport(l, state, output, nil); err != nil {
			return output, err
		}
	}
	if err = publishReviewQueue(l, bound); err != nil {
		return output, err
	}
	if err = removeAgentExport(seq, run, batchesBytes, vision, replies, receiptsRaw); err != nil {
		return output, err
	}
	return output, nil
}

func rejectUsedAgentRun(l *ledger, run string) error {
	for _, record := range l.records {
		if record.Kind == "agent_check" && record.AgentRunID == run {
			return errors.New("agent run already completed")
		}
	}
	_, err := os.Lstat(filepath.Join(l.work, "ocr", "agent-results", run))
	if err == nil {
		return errors.New("agent run already used")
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
	if err = snapshot.verify(parent); err != nil {
		return err
	}
	cleanup := ".cleanup-" + run
	if err = renameExclusive(int(parent.Fd()), run, cleanup); err != nil {
		return err
	}
	if err = syncDirectory(parent); err != nil {
		return err
	}
	snapshot.name = cleanup
	if err = snapshot.remove(parent); err != nil {
		return err
	}
	return syncDirectory(parent)
}

func cleanupAgentExport(l *ledger, run string) error {
	parentPath := filepath.Join(l.work, "ocr", "agent")
	parent, err := releaseverify.OpenPrivateDirectory(parentPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	name := ".cleanup-" + run
	var st unix.Stat_t
	if err = unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	shape := agentStageShape()
	shape.files["receipts.jsonl"] = true
	shape.limits["receipts.jsonl"] = 63 * 2048
	snapshot, err := inspectStageNode(parent, l.file, nil, name, "", shape)
	if err != nil {
		return err
	}
	if err = l.lock.verify(); err != nil {
		return err
	}
	if err = syncDirectory(parent); err != nil {
		return err
	}
	if err = snapshot.remove(parent); err != nil {
		return err
	}
	return syncDirectory(parent)
}
