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

func newCorrectionHandoff(b correctionBatches) (agentHandoff, error) {
	if !validHex(b.RunID, 32) || !validHex(b.SourceCheckManifestSHA256, 64) || b.Code == "" || b.Version == "" || len(b.Batches) == 0 {
		return agentHandoff{}, errors.New("invalid correction handoff identity")
	}
	h := agentHandoff{SchemaVersion: 1, RunID: b.RunID, Operation: "correction", Code: b.Code, Version: b.Version, InputManifestSHA256: b.SourceCheckManifestSHA256, BatchPageCounts: []int{}, FailedBatches: []int{}}
	for _, batch := range b.Batches {
		h.BatchPageCounts = append(h.BatchPageCounts, len(batch.Pages))
	}
	return h, nil
}

func readCorrectionHandoff(work, run, code, version string) (agentHandoff, error) {
	var h agentHandoff
	path := filepath.Join(work, "ocr", "correction", run)
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return h, err
	}
	defer func() { _ = dir.Close() }()
	data, err := readPrivateAt(dir, "handoff.json", 1024*1024)
	if err != nil {
		return h, err
	}
	raw, err := readPrivateAt(dir, "batches.json", maxBundleBatchesBytes)
	if err != nil {
		return h, err
	}
	var batches correctionBatches
	if json.Unmarshal(raw, &batches) != nil {
		return h, errors.New("invalid correction batches")
	}
	expected, err := newCorrectionHandoff(batches)
	if err != nil {
		return h, err
	}
	encoded, err := json.Marshal(expected)
	if err != nil || !bytes.Equal(encoded, data) || expected.RunID != run || expected.Code != code || expected.Version != version {
		return agentHandoff{}, errors.New("invalid correction handoff")
	}
	return expected, verifyDirectoryIdentity(path, dir)
}

func readCorrectionRun(work, run string, in correctionInput) ([]byte, [][]byte, []byte, error) {
	recipe, recipeDigest, err := encodeCorrectionRecipe()
	if err != nil {
		return nil, nil, nil, err
	}
	batches, findings, err := encodeCorrectionBatches(run, in.baseBundle(), in.sourceDigest, recipeDigest, correctionTermsID, in.termsDigest, in.findings)
	if err != nil {
		return nil, nil, nil, err
	}
	var parsed correctionBatches
	if json.Unmarshal(batches, &parsed) != nil {
		return nil, nil, nil, errors.New("invalid correction batches")
	}
	edition, err := json.Marshal(struct {
		Code    string `json:"code"`
		Version string `json:"version"`
	}{in.vision.Vision.Code, in.vision.Vision.Version})
	if err != nil {
		return nil, nil, nil, err
	}
	h, err := newCorrectionHandoff(parsed)
	if err != nil {
		return nil, nil, nil, err
	}
	handoff, err := json.Marshal(h)
	if err != nil {
		return nil, nil, nil, err
	}
	root := filepath.Join(work, "ocr", "correction", run)
	dir, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		return nil, nil, nil, err
	}
	defer func() { _ = dir.Close() }()
	fixed := map[string][]byte{"recipe.json": recipe, "instruction.txt": []byte(correctionInstruction), "schema.json": []byte(correctionSchema), "edition.json": edition, "batches.json": batches, "handoff.json": handoff}
	expected := map[string]bool{"receipts.jsonl": true, "batches": true}
	for name, want := range fixed {
		expected[name] = true
		data, e := readPrivateAt(dir, name, int64(len(want)))
		if e != nil || !bytes.Equal(data, want) {
			return nil, nil, nil, errors.New("correction export member mismatch")
		}
	}
	receipts, err := readPrivateAtAllowEmpty(dir, "receipts.jsonl", 63*2048, true)
	if errors.Is(err, os.ErrNotExist) {
		delete(expected, "receipts.jsonl")
	} else if err != nil {
		return nil, nil, nil, correctionImportPhase("receipts", err)
	}
	if err = bundleEntries(dir, expected); err != nil {
		return nil, nil, nil, err
	}
	replies, err := readCorrectionBatches(filepath.Join(root, "batches"), run, batches, parsed, findings)
	if identityErr := verifyDirectoryIdentity(root, dir); identityErr != nil {
		return nil, nil, nil, identityErr
	}
	return batches, replies, receipts, err
}

func readCorrectionBatches(path, run string, batches []byte, parsed correctionBatches, findings map[int][]byte) ([][]byte, error) {
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	expected := map[string]bool{}
	replies := make([][]byte, len(parsed.Batches))
	var failures []error
	for i, batch := range parsed.Batches {
		name := strconv.Itoa(i + 1)
		expected[name] = true
		binding, e := encodeCorrectionBinding(run, batches, i+1)
		if e != nil {
			return nil, e
		}
		replies[i], e = readCorrectionBatch(filepath.Join(path, name), batch, binding, findings[i+1])
		if e != nil {
			failures = append(failures, &AgentBatchError{Batch: batch.Batch, Err: e})
			if _, statErr := os.Lstat(filepath.Join(path, name)); errors.Is(statErr, os.ErrNotExist) {
				delete(expected, name)
			}
		}
	}
	if err = bundleEntries(dir, expected); err != nil {
		return nil, err
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return nil, err
	}
	return replies, errors.Join(failures...)
}

func readCorrectionBatch(path string, batch correctionBatch, binding, findings []byte) ([]byte, error) {
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	expected := map[string]bool{"reply.json": true}
	for name, want := range map[string][]byte{"binding.json": binding, "findings.json": findings} {
		expected[name] = true
		data, e := readPrivateAt(dir, name, int64(len(want)))
		if e != nil || !bytes.Equal(data, want) {
			return nil, errors.New("correction batch member mismatch")
		}
	}
	for i, page := range batch.Pages {
		for suffix, ref := range map[string]fileReference{".jpg": page.Image, ".txt": page.Text} {
			name := strconv.Itoa(i+1) + suffix
			expected[name] = true
			limit := int64(maxPageBytes)
			if suffix == ".txt" {
				limit = maxPageTextBytes
			}
			if e := verifyBundleMemberAllowEmpty(dir, name, ref, limit, suffix == ".txt", nil); e != nil {
				return nil, errors.New("correction batch member mismatch")
			}
		}
	}
	reply, err := readPrivateAt(dir, "reply.json", maxCorrectionReplyBytes)
	if err != nil {
		return nil, correctionImportPhase("replies", err)
	}
	if err = bundleEntries(dir, expected); err != nil {
		return nil, err
	}
	return reply, verifyDirectoryIdentity(path, dir)
}
