package ocr

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func recoverAgentVerified(l *ledger, run, visionKey string, vision bundleContents, terms string, start, end time.Time, now func() time.Time, prepare ...func([]byte) error) (AgentImportResult, error) {
	var output AgentImportResult
	parentPath := filepath.Join(l.work, "ocr", "agent-results")
	parent, err := releaseverify.OpenPrivateDirectory(parentPath)
	if err != nil {
		return output, err
	}
	defer func() { _ = parent.Close() }()
	snapshot, err := inspectStageNode(parent, l.file, nil, run, "", agentEvidenceStageShape())
	if err != nil {
		return output, err
	}
	evidencePath := filepath.Join(parentPath, run)
	evidence, err := readAgentEvidenceDirectory(evidencePath, run)
	if err != nil {
		return output, err
	}
	dir, err := releaseverify.OpenPrivateDirectory(evidencePath)
	if err != nil {
		return output, err
	}
	defer func() { _ = dir.Close() }()
	raw, err := readPrivateAt(dir, "check.json", 16*1024*1024)
	if err != nil {
		return output, err
	}
	batches, err := readPrivateAt(dir, "batches.json", 1024*1024)
	if err != nil {
		return output, err
	}
	repliesPath := filepath.Join(evidencePath, "replies")
	repliesDir, err := releaseverify.OpenPrivateDirectory(repliesPath)
	if err != nil {
		return output, err
	}
	defer func() { _ = repliesDir.Close() }()
	replies := make([][]byte, len(evidence.Replies))
	for i, ref := range evidence.Replies {
		replies[i], err = readPrivateAt(repliesDir, strconv.Itoa(i+1)+".json", 262144)
		if err != nil || int64(len(replies[i])) != ref.Size || hashLine(replies[i]) != ref.SHA256 {
			return output, errors.New("agent evidence reply mismatch")
		}
	}
	files := map[string][]byte{"check.json": raw, "batches.json": batches}
	for i, reply := range replies {
		files["replies/"+strconv.Itoa(i+1)+".json"] = reply
	}
	if err = agentSnapshotMatches(snapshot, "", files); err != nil || len(files) != 0 {
		return output, errors.New("agent evidence changed")
	}
	computed, canonical, err := recomputeAgentEvidence(run, vision, terms, batches, replies, evidence.Receipts, start, end)
	if err != nil || !bytes.Equal(canonical, raw) {
		return output, errors.New("agent evidence result mismatch")
	}
	if err = verifyDirectoryIdentity(repliesPath, repliesDir); err != nil {
		return output, err
	}
	if err = verifyDirectoryIdentity(evidencePath, dir); err != nil {
		return output, err
	}
	if err = snapshot.verify(parent); err != nil {
		return output, err
	}
	current, err := readBundle(l.work, "vision", visionKey)
	if err != nil || !bytes.Equal(current.Manifest, vision.Manifest) || current.InputSHA256 != vision.InputSHA256 {
		return output, errors.New("vision bundle changed")
	}
	if len(prepare) > 1 {
		return output, errors.New("invalid handoff preparation")
	}
	if len(prepare) == 1 && prepare[0] != nil {
		if err = prepare[0](batches); err != nil {
			return output, err
		}
	}
	var record *ledgerRecord
	for i := range l.records {
		r := &l.records[i]
		if r.Kind != "agent_check" {
			continue
		}
		if r.CheckKey == computed.CheckKey && r.AgentRunID != run {
			return output, errors.New("agent check already completed")
		}
		if r.AgentRunID == run {
			if record != nil || r.CheckKey != computed.CheckKey || r.ModelID != computed.ModelID || r.TermsID != agentTermsID || r.TermsDigest != terms || r.Evidence != hashLine(raw) {
				return output, errors.New("agent record mismatch")
			}
			record = r
		}
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return output, err
	}
	if err = verifyDirectoryIdentity(parentPath, parent); err != nil {
		return output, err
	}
	if err = l.lock.verify(); err != nil {
		return output, err
	}
	if err = snapshot.verify(parent); err != nil {
		return output, err
	}
	if err = syncDirectory(parent); err != nil {
		return output, err
	}
	if record == nil {
		if err = seq.appendAgentCheck(run, computed.CheckKey, computed.ModelID, agentTermsID, terms, hashLine(raw), now().UTC().Format(time.RFC3339Nano)); err != nil {
			return output, err
		}
		record = &l.records[len(l.records)-1]
	}
	if err = finishAgentBundle(l, seq, vision, computed, raw, batches, replies, *record); err != nil {
		return output, err
	}
	if err = cleanupAgentExport(l, run); err != nil {
		return output, err
	}
	exportPath := filepath.Join(l.work, "ocr", "agent", run)
	if _, err = os.Lstat(exportPath); err == nil {
		exported, receiptsRaw, e := readAgentExport(exportPath, batches, vision)
		if e != nil {
			return output, e
		}
		receipts, model, e := validateAgentReceipts(receiptsRaw, exported, start, end)
		if e != nil || model != computed.ModelID || len(exported) != len(replies) {
			return output, errors.New("agent export mismatch")
		}
		for i := range exported {
			if !bytes.Equal(exported[i], replies[i]) {
				return output, errors.New("agent export mismatch")
			}
		}
		for i := range receipts {
			if receipts[i] != computed.Receipts[i] {
				return output, errors.New("agent export receipt mismatch")
			}
		}
		if e = removeAgentExport(seq, run, batches, vision, replies, receiptsRaw); e != nil {
			return output, e
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return output, err
	}
	return AgentImportResult{Key: computed.CheckKey, Verdict: computed.Result.Verdict, Pages: len(vision.Pages), Findings: len(computed.Result.Findings), DroppedEqual: computed.Result.DroppedEqual}, nil
}
