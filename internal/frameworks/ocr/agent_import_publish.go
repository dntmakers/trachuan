package ocr

import (
	"bytes"
	"encoding/hex"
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

type agentImportPlan struct {
	check        readingCheck
	vision       bundleContents
	window       func(time.Time) (time.Time, time.Time)
	dependencies func() error
}

func importAgentVerified(l *ledger, run, visionKey string, vision bundleContents, terms string, start, end time.Time, now func() time.Time, verified ...func()) (AgentImportResult, error) {
	return importAgentVerifiedWithState(l, run, visionKey, vision, terms, start, end, now, nil, verified...)
}

func importAgentVerifiedWithState(l *ledger, run, visionKey string, vision bundleContents, terms string, start, end time.Time, now func() time.Time, state *verifiedAgentState, verified ...func()) (AgentImportResult, error) {
	check, err := visionReadingCheck(visionKey, vision, terms)
	if err != nil {
		return AgentImportResult{}, err
	}
	plan := agentImportPlan{check: check, vision: vision, window: func(time.Time) (time.Time, time.Time) { return start, end }}
	return importPlanVerified(l, run, plan, now, state, verified...)
}

func importPlanVerified(l *ledger, run string, plan agentImportPlan, now func() time.Time, state *verifiedAgentState, verified ...func()) (AgentImportResult, error) {
	var output AgentImportResult
	if !validHex(run, 32) {
		return output, errors.New("invalid agent run")
	}
	if err := rejectUsedAgentRun(l, run); err != nil {
		return output, err
	}
	if len(verified) > 1 {
		return output, errors.New("invalid batch verification callback")
	}
	check, reading := plan.check, plan.check.reading
	batchesBytes, _, err := encodeReadingBatches(run, reading, check.recipeDigest, check.termsID, check.terms)
	if err != nil {
		return output, err
	}
	replies, receiptsRaw, readErr := readAgentExport(filepath.Join(l.work, "ocr", "agent", run), batchesBytes)
	if readErr != nil && agentFailedBatches(readErr) == nil {
		return output, readErr
	}
	at := now().UTC()
	start, end := plan.window(at)
	var callback func()
	if len(verified) == 1 {
		callback = verified[0]
	}
	evidence, evidenceBytes, err := computeReadingEvidence(run, check, batchesBytes, replies, receiptsRaw, start, end, readErr, callback)
	if err != nil {
		return output, err
	}
	for _, r := range l.records {
		if r.Kind == "agent_check" && r.CheckKey == evidence.CheckKey {
			return output, errors.New("agent check already completed")
		}
	}
	record := ledgerRecord{Kind: "agent_check", AgentRunID: run, CheckKey: evidence.CheckKey, ModelID: evidence.ModelID, TermsID: check.termsID, TermsDigest: check.terms, Evidence: hashLine(evidenceBytes), At: at.Format(time.RFC3339Nano)}
	if reading.operation == "corrected_check" {
		record.CorrectedManifestSHA256 = reading.manifest
	}
	if err = l.checkAppendBatch([]ledgerRecord{record}); err != nil {
		return output, err
	}
	record.RunID, record.Previous, record.Sequence = l.runID, l.head, uint64(len(l.records))
	bundleFiles, bound, err := prepareAgentBundle(l, check, evidence, evidenceBytes, batchesBytes, replies, record)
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
	currentVision, err := readBundle(l.work, "vision", reading.visionKey)
	if err != nil || !bytes.Equal(currentVision.Manifest, plan.vision.Manifest) || currentVision.InputSHA256 != plan.vision.InputSHA256 {
		return output, errors.New("vision bundle changed")
	}
	if state == nil {
		state = &verifiedAgentState{}
	}
	commit := agentCommit{operation: reading.operation, run: run, key: evidence.CheckKey, evidence: members, bundle: bundleFiles, record: record, dependencies: plan.dependencies, review: bound}
	if err = seq.commitAgentRun(commit, state); err != nil {
		return output, err
	}
	result := evidence.Result
	output = AgentImportResult{Key: evidence.CheckKey, Verdict: result.Verdict, Pages: len(reading.pages), Findings: len(result.Findings), DroppedEqual: result.DroppedEqual}
	if err = removeAgentExport(seq, run, batchesBytes, replies, receiptsRaw); err != nil {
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

func removeAgentExport(seq *ledgerSequence, run string, batches []byte, replies [][]byte, receipts []byte) error {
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
	current, currentReceipts, err := readAgentExport(filepath.Join(parentPath, run), batches)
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
	if err = bindAgentExportSnapshot(snapshot, hashLine(batches)); err != nil {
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

func cleanupAgentExport(l *ledger, run, batchesDigest string) error {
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
	if err = bindAgentExportSnapshot(snapshot, batchesDigest); err != nil {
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

func bindAgentExportSnapshot(snapshot *stageNode, batchesDigest string) error {
	if snapshot == nil || !snapshot.dir || !validHex(batchesDigest, 64) {
		return errors.New("invalid agent export snapshot")
	}
	for i, child := range snapshot.children {
		if child.name != "batches.json" {
			continue
		}
		if child.dir || hex.EncodeToString(child.digest[:]) != batchesDigest {
			return errors.New("agent export belongs to another run")
		}
		snapshot.children = append(append(snapshot.children[:i:i], snapshot.children[i+1:]...), child)
		return nil
	}
	var files func(*stageNode) bool
	files = func(n *stageNode) bool {
		for _, child := range n.children {
			if !child.dir || files(child) {
				return true
			}
		}
		return false
	}
	if files(snapshot) {
		return errors.New("agent export lost its descriptor")
	}
	return nil
}
