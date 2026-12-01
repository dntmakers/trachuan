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

func readAgentExport(root string, expected []byte, vision bundleContents) ([][]byte, []byte, error) {
	dir, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = dir.Close() }()
	var batches agentBatches
	if json.Unmarshal(expected, &batches) != nil {
		return nil, nil, errors.New("invalid batches")
	}
	edition, err := json.Marshal(struct {
		Code    string `json:"code"`
		Version string `json:"version"`
	}{vision.Vision.Code, vision.Vision.Version})
	if err != nil {
		return nil, nil, err
	}
	handoff, err := encodeAgentHandoff(batches)
	if err != nil {
		return nil, nil, err
	}
	for name, want := range map[string][]byte{"instruction.txt": []byte(Instruction), "schema.json": []byte(Schema), "edition.json": edition, "batches.json": expected, "handoff.json": handoff} {
		data, e := readPrivateAt(dir, name, int64(len(want)))
		if e != nil || !bytes.Equal(data, want) {
			return nil, nil, errors.New("agent export member mismatch")
		}
	}
	receipts, err := readPrivateAt(dir, "receipts.jsonl", 63*2048)
	if err != nil {
		return nil, nil, err
	}
	if err = bundleEntries(dir, map[string]bool{"instruction.txt": true, "schema.json": true, "edition.json": true, "batches.json": true, "handoff.json": true, "receipts.jsonl": true, "batches": true}); err != nil {
		return nil, nil, err
	}
	batchesPath := filepath.Join(root, "batches")
	batchDir, err := releaseverify.OpenPrivateDirectory(batchesPath)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = batchDir.Close() }()
	expectedDirs := map[string]bool{}
	replies := make([][]byte, 0, len(batches.Batches))
	var failures []error
	for i, batch := range batches.Batches {
		name := strconv.Itoa(i + 1)
		expectedDirs[name] = true
		reply, e := readAgentBatch(filepath.Join(batchesPath, name), batch)
		if e != nil {
			failures = append(failures, &AgentBatchError{Batch: batch.Batch, Err: e})
			if _, statErr := os.Lstat(filepath.Join(batchesPath, name)); errors.Is(statErr, os.ErrNotExist) {
				delete(expectedDirs, name)
			}
		}
		replies = append(replies, reply)
	}
	if err = bundleEntries(batchDir, expectedDirs); err != nil {
		return nil, nil, err
	}
	if err = verifyDirectoryIdentity(batchesPath, batchDir); err != nil {
		return nil, nil, err
	}
	if err = verifyDirectoryIdentity(root, dir); err != nil {
		return nil, nil, err
	}
	if len(failures) != 0 {
		return replies, receipts, errors.Join(failures...)
	}
	return replies, receipts, nil
}

func readAgentBatch(path string, batch agentBatch) ([]byte, error) {
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	expected := map[string]bool{"reply.json": true}
	for i, page := range batch.Pages {
		n := strconv.Itoa(i + 1)
		for suffix, ref := range map[string]fileReference{".jpg": page.Image, ".txt": page.Text} {
			name := n + suffix
			expected[name] = true
			data, e := readPrivateAtAllowEmpty(dir, name, ref.Size, true)
			if e != nil || int64(len(data)) != ref.Size || hashLine(data) != ref.SHA256 {
				return nil, errors.New("agent batch member mismatch")
			}
		}
	}
	reply, err := readPrivateAt(dir, "reply.json", 262144)
	if err != nil {
		return nil, err
	}
	if err = bundleEntries(dir, expected); err != nil {
		return nil, err
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return nil, err
	}
	return reply, nil
}
