package ocr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCorrectionBatchEdits_CancelOnOnePage(t *testing.T) {
	image := strings.Repeat("a", 64)
	pages := []bundlePage{{Page: 1, Text: "A", ImageSHA256: image}, {Page: 2, Text: "7", ImageSHA256: image}}
	findings := []checkFinding{{Page: 1, Kind: "extra_text", OCR: "A"}, {Page: 1, Kind: "missing_text", PDF: "A"}, {Page: 2, Kind: "date", OCR: "7", PDF: "8"}}
	var edits []correctionEdit
	for i, finding := range findings {
		digest, err := findingDigest(finding)
		if err != nil {
			t.Fatal(err)
		}
		edit := correctionEdit{Page: finding.Page, FindingSHA256: digest, AnchorSide: "none"}
		switch i {
		case 0:
			edit.Before = "A"
		case 1:
			edit.After, edit.AnchorSide, edit.Anchor = "A", "after", "A"
		case 2:
			edit.Before, edit.After = "7", "8"
		}
		edits = append(edits, edit)
	}
	if err := validateCorrectionBatchEdits(pages, findings, edits); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits[:2]); err == nil {
		t.Fatal("accepted unchanged edition")
	}
}

func TestCorrectionBatchEdits_ValidAcrossEdition(t *testing.T) {
	run := strings.Repeat("a", 32)
	image := strings.Repeat("b", 64)
	pages := []bundlePage{{Page: 1, Text: "7", ImageSHA256: image}, {Page: 2, Text: "", ImageSHA256: image}}
	findings := []checkFinding{{Page: 1, Kind: "extra_text", OCR: "7"}, {Page: 2, Kind: "missing_text", PDF: "8"}}
	parsed := correctionBatches{Batches: []correctionBatch{{Batch: 1, Pages: []agentBatchPage{{PhysicalPage: 1}}}, {Batch: 2, Pages: []agentBatchPage{{PhysicalPage: 2}}}}}
	batches := []byte(`{"synthetic":true}`)
	replies := make([][]byte, 2)
	for i, finding := range findings {
		digest, err := findingDigest(finding)
		if err != nil {
			t.Fatal(err)
		}
		binding, err := encodeCorrectionBinding(run, batches, i+1)
		if err != nil {
			t.Fatal(err)
		}
		edit := correctionEdit{Page: 1, FindingSHA256: digest, AnchorSide: "none"}
		if i == 0 {
			edit.Before = "7"
		} else {
			edit.After = "8"
		}
		raw, err := json.Marshal(edit)
		if err != nil {
			t.Fatal(err)
		}
		replies[i] = []byte(`{"binding":` + string(binding) + `,"edits":[` + string(raw) + `]}`)
	}
	in := correctionInput{vision: bundleContents{Pages: pages}, findings: findings}
	edits, err := correctionBatchEdits(in, run, batches, parsed, replies)
	if err != nil {
		t.Fatal(err)
	}
	_, corrected, _, err := proveCorrectionEdits(pages, findings, edits)
	if err != nil || corrected[0].Text != "" || corrected[1].Text != "8" {
		t.Fatalf("corrected=%+v err=%v", corrected, err)
	}
}
