package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
)

func agentExportMembers(raw []byte) (agentBatches, map[string][]byte, error) {
	var batches agentBatches
	if json.Unmarshal(raw, &batches) != nil {
		return batches, nil, errors.New("invalid batches")
	}
	operation, _, err := agentBatchesOperation(batches)
	if err != nil {
		return batches, nil, err
	}
	edition, err := json.Marshal(struct {
		Code    string `json:"code"`
		Version string `json:"version"`
	}{batches.Code, batches.Version})
	if err != nil {
		return batches, nil, err
	}
	handoff, err := encodeAgentHandoff(batches)
	if err != nil {
		return batches, nil, err
	}
	members := map[string][]byte{"instruction.txt": []byte(Instruction), "schema.json": []byte(Schema), "edition.json": edition, "batches.json": raw, "handoff.json": handoff}
	if operation == "corrected_check" {
		recipe, digest, e := encodeCorrectedCheckRecipe()
		if e != nil || digest != batches.RecipeSHA256 {
			return batches, nil, errors.New("invalid corrected check recipe")
		}
		members["recipe.json"], members["schema.json"] = recipe, []byte(correctedCheckSchema)
	}
	for i := range batches.Batches {
		prefix := "batches/" + strconv.Itoa(i+1) + "/"
		members[prefix+"reply.json"] = []byte{}
		if operation == "corrected_check" {
			binding, e := encodeReplyBinding(batches.RunID, operation, raw, i+1)
			if e != nil {
				return batches, nil, e
			}
			members[prefix+"binding.json"] = binding
		}
	}
	return batches, members, nil
}

func readAgentExport(root string, expected []byte) ([][]byte, []byte, error) {
	dir, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = dir.Close() }()
	batches, members, err := agentExportMembers(expected)
	if err != nil {
		return nil, nil, err
	}
	entries := map[string]bool{"receipts.jsonl": true, "batches": true}
	for name, want := range members {
		if strings.HasPrefix(name, "batches/") {
			continue
		}
		entries[name] = true
		data, e := readPrivateAt(dir, name, int64(len(want)))
		if e != nil || !bytes.Equal(data, want) {
			return nil, nil, errors.New("agent export member mismatch")
		}
	}
	receipts, err := readPrivateAtAllowEmpty(dir, "receipts.jsonl", 63*2048, true)
	if errors.Is(err, os.ErrNotExist) {
		delete(entries, "receipts.jsonl")
	} else if err != nil {
		return nil, nil, err
	}
	if err = bundleEntries(dir, entries); err != nil {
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
		reply, e := readAgentBatch(filepath.Join(batchesPath, name), batch, members["batches/"+name+"/binding.json"])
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

func readAgentBatch(path string, batch agentBatch, binding []byte) ([]byte, error) {
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	expected := map[string]bool{"reply.json": true}
	if binding != nil {
		expected["binding.json"] = true
		data, e := readPrivateAt(dir, "binding.json", int64(len(binding)))
		if e != nil || !bytes.Equal(data, binding) {
			return nil, errors.New("agent batch binding mismatch")
		}
	}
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
	reply, err := readPrivateAt(dir, "reply.json", maxCorrectionReplyBytes)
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
