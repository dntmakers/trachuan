package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
)

func agentResultKinds(operation string) (string, string, error) {
	switch operation {
	case "vision_check":
		return "agent-results", "check", nil
	case "correction":
		return "correction-results", "corrected", nil
	}
	return "", "", errors.New("invalid agent operation")
}

func (s *ledgerSequence) publishAgentResult(operation, run, key string, evidence, bundle map[string][]byte, record ledgerRecord, verifyDependencies func() error) error {
	results, kind, err := agentResultKinds(operation)
	if err != nil {
		return err
	}
	if recordOperation, recordKey, ok := agentCompletionOperation(record); !ok || recordOperation != operation || recordKey != key || record.AgentRunID != run {
		return errors.New("agent record does not match publication")
	}
	if err = s.publishBundle(results, run, evidence); err != nil {
		return err
	}
	evidenceDir, err := inspectPublishedAgent(s, filepath.Join(s.ledger.work, "ocr", results), run, stageShapeFor(results), evidence)
	if err != nil {
		return err
	}
	defer func() { _ = evidenceDir.parent.Close() }()
	if err = s.publishAgentBundle(operation, run, key, bundle); err != nil {
		return err
	}
	bundleDir, err := inspectPublishedAgent(s, filepath.Join(s.ledger.work, "ocr", "agent-bundles", operation, key), run, stageShapeFor(kind), bundle)
	if err != nil {
		return err
	}
	defer func() { _ = bundleDir.parent.Close() }()
	if err = s.syncAgentAncestors(operation, key); err != nil {
		return err
	}
	if operation == "correction" && verifyDependencies == nil {
		return errors.New("missing correction dependency proof")
	}
	if verifyDependencies != nil {
		if err = verifyDependencies(); err != nil {
			return err
		}
	}
	if err = errors.Join(evidenceDir.verify(), bundleDir.verify()); err != nil {
		return err
	}
	return s.append(record)
}

func (s *ledgerSequence) publishAgentBundle(operation, run, key string, files map[string][]byte) error {
	_, kind, err := agentResultKinds(operation)
	if err != nil {
		return err
	}
	if s == nil || s.ledger == nil || s.ledger.lock == nil || !validHex(run, 32) || !validHex(key, 64) {
		return errors.New("invalid agent bundle identity")
	}
	if err = s.ledger.verifyState(s.ledger.head, len(s.ledger.records), s.ledger.head, uint64(len(s.ledger.records)-1)); err != nil {
		return err
	}
	parent := filepath.Join(s.ledger.work, "ocr")
	for _, name := range []string{"agent-bundles", operation, key} {
		parent, err = s.ensureChildDirectory(parent, name)
		if err != nil {
			return err
		}
	}
	return s.publishBundleInParent(parent, kind, run, files, nil)
}

func (s *ledgerSequence) publishAgent(run, visionKey string, bundle bundleContents, batches []byte) error {
	if !validHex(run, 32) {
		return errors.New("invalid agent run")
	}
	current, err := readBundle(s.ledger.work, "vision", visionKey)
	if err != nil {
		return err
	}
	if !bytes.Equal(current.Manifest, bundle.Manifest) || current.InputSHA256 != bundle.InputSHA256 {
		return errors.New("vision bundle changed")
	}
	var parsed agentBatches
	if json.Unmarshal(batches, &parsed) != nil || parsed.RunID != run || parsed.VisionManifestSHA256 != hashLine(bundle.Manifest) || len(parsed.Batches) != (len(current.Pages)+7)/8 {
		return errors.New("invalid agent batches")
	}
	canonical, _, err := encodeAgentBatches(run, current, parsed.RecipeSHA256, parsed.TermsID, parsed.TermsSHA256)
	if err != nil || !bytes.Equal(canonical, batches) {
		return errors.New("invalid agent batches")
	}
	edition, err := json.Marshal(struct {
		Code    string `json:"code"`
		Version string `json:"version"`
	}{current.Vision.Code, current.Vision.Version})
	if err != nil {
		return err
	}
	handoff, err := encodeAgentHandoff(parsed)
	if err != nil {
		return err
	}
	files := map[string][]byte{"instruction.txt": []byte(Instruction), "schema.json": []byte(Schema), "edition.json": edition, "batches.json": batches, "handoff.json": handoff}
	export := &exportStage{imagePath: filepath.Join(s.ledger.work, "ocr", "vision", visionKey, "images"), references: map[string]fileReference{}}
	for i, batch := range parsed.Batches {
		prefix := "batches/" + strconv.Itoa(i+1) + "/"
		files[prefix+"reply.json"] = []byte{}
		for j, page := range batch.Pages {
			name := prefix + strconv.Itoa(j+1)
			files[name+".jpg"], files[name+".txt"] = nil, nil
			export.references[name+".jpg"], export.references[name+".txt"] = page.Image, page.Text
			export.pages = append(export.pages, exportPage{i + 1, j + 1, page.PhysicalPage, page.Image, page.Text, current.Pages[page.PhysicalPage-1].Text})
		}
	}
	return s.publishExport("agent", run, files, export)
}
