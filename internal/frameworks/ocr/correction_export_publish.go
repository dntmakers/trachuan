package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
)

type replyBinding struct {
	RunID            string `json:"run_id"`
	Operation        string `json:"operation"`
	BatchInputSHA256 string `json:"batch_input_sha256"`
}

func encodeCorrectionBinding(run string, batches []byte, batch int) ([]byte, error) {
	return encodeReplyBinding(run, "correction", batches, batch)
}

func encodeReplyBinding(run, operation string, batches []byte, batch int) ([]byte, error) {
	input, err := json.Marshal(struct {
		BatchesSHA256 string `json:"batches_sha256"`
		Batch         int    `json:"batch"`
	}{hashLine(batches), batch})
	if err != nil {
		return nil, err
	}
	return json.Marshal(replyBinding{run, operation, hashLine(input)})
}
func correctionExpectedFiles(run string, files map[string][]byte) (map[string]bool, error) {
	var batches correctionBatches
	if json.Unmarshal(files["batches.json"], &batches) != nil || batches.SchemaVersion != 2 || batches.RunID != run || len(batches.Batches) < 1 || len(batches.Batches) > 63 {
		return nil, errors.New("invalid correction batches")
	}
	canonical, err := json.Marshal(batches)
	if err != nil || !bytes.Equal(canonical, files["batches.json"]) {
		return nil, errors.New("noncanonical correction batches")
	}
	expected := map[string]bool{"recipe.json": true, "instruction.txt": true, "schema.json": true, "edition.json": true, "batches.json": true, "handoff.json": true}
	pages := 0
	for i, batch := range batches.Batches {
		if batch.Batch != i+1 || len(batch.Pages) < 1 || len(batch.Pages) > 8 || i < len(batches.Batches)-1 && len(batch.Pages) != 8 {
			return nil, errors.New("invalid correction batch")
		}
		pages += len(batch.Pages)
		if pages > maxPages {
			return nil, errors.New("too many correction pages")
		}
		prefix := "batches/" + strconv.Itoa(i+1) + "/"
		for _, name := range []string{"reply.json", "binding.json", "findings.json"} {
			expected[prefix+name] = true
		}
		binding, e := encodeCorrectionBinding(run, files["batches.json"], i+1)
		if e != nil || !bytes.Equal(binding, files[prefix+"binding.json"]) || len(files[prefix+"reply.json"]) != 0 {
			return nil, errors.New("invalid correction binding")
		}
		findings := files[prefix+"findings.json"]
		if int64(len(findings)) != batch.Findings.Size || hashLine(findings) != batch.Findings.SHA256 {
			return nil, errors.New("invalid correction findings")
		}
		for j := range batch.Pages {
			expected[prefix+strconv.Itoa(j+1)+".jpg"] = true
			expected[prefix+strconv.Itoa(j+1)+".txt"] = true
		}
	}
	if len(expected) != len(files) {
		return nil, errors.New("incomplete correction export")
	}
	for name := range expected {
		if _, ok := files[name]; !ok {
			return nil, errors.New("incomplete correction export")
		}
	}
	return expected, nil
}
func (s *ledgerSequence) publishCorrection(run, visionKey string, vision bundleContents, pages []bundlePage, recipe, batches []byte, findings map[int][]byte) error {
	current, err := readBundle(s.ledger.work, "vision", visionKey)
	if err != nil {
		return err
	}
	if !bytes.Equal(current.Manifest, vision.Manifest) || current.InputSHA256 != vision.InputSHA256 {
		return errors.New("vision bundle changed")
	}
	if len(pages) != len(current.Pages) {
		return errors.New("correction base changed")
	}
	var parsed correctionBatches
	if json.Unmarshal(batches, &parsed) != nil || parsed.RunID != run || parsed.VisionManifestSHA256 != hashLine(current.Manifest) || parsed.RecipeSHA256 != hashLine(recipe) {
		return errors.New("invalid correction batches")
	}
	edition, err := json.Marshal(struct {
		Code    string `json:"code"`
		Version string `json:"version"`
	}{current.Vision.Code, current.Vision.Version})
	if err != nil {
		return err
	}
	h := agentHandoff{SchemaVersion: 1, RunID: run, Operation: "correction", Code: parsed.Code, Version: parsed.Version, InputManifestSHA256: parsed.SourceCheckManifestSHA256, BatchPageCounts: []int{}, FailedBatches: []int{}}
	for _, b := range parsed.Batches {
		h.BatchPageCounts = append(h.BatchPageCounts, len(b.Pages))
	}
	handoff, err := json.Marshal(h)
	if err != nil {
		return err
	}
	files := map[string][]byte{"recipe.json": recipe, "instruction.txt": []byte(correctionInstruction), "schema.json": []byte(correctionSchema), "edition.json": edition, "batches.json": batches, "handoff.json": handoff}
	export := &exportStage{imagePath: filepath.Join(s.ledger.work, "ocr", "vision", visionKey, "images"), references: map[string]fileReference{}}
	for i, b := range parsed.Batches {
		prefix := "batches/" + strconv.Itoa(i+1) + "/"
		files[prefix+"findings.json"] = findings[i+1]
		files[prefix+"reply.json"] = []byte{}
		binding, e := encodeCorrectionBinding(run, batches, i+1)
		if e != nil {
			return e
		}
		files[prefix+"binding.json"] = binding
		for j, p := range b.Pages {
			if p.PhysicalPage < 1 || p.PhysicalPage > len(current.Pages) {
				return errors.New("invalid correction page")
			}
			idx := p.PhysicalPage - 1
			ref := current.Vision.Images[idx]
			text := pages[idx].Text
			if p.Image != ref || pages[idx].Page != p.PhysicalPage || pages[idx].ImageSHA256 != ref.SHA256 || p.Text.SHA256 != hashLine([]byte(text)) || p.Text.Size != int64(len(text)) {
				return errors.New("correction page changed")
			}
			name := prefix + strconv.Itoa(j+1)
			files[name+".jpg"], files[name+".txt"] = nil, nil
			export.references[name+".jpg"], export.references[name+".txt"] = p.Image, p.Text
			export.pages = append(export.pages, exportPage{i + 1, j + 1, p.PhysicalPage, p.Image, p.Text, text})
		}
	}
	return s.publishExport("correction", run, files, export)
}
