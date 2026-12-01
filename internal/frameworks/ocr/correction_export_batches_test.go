package ocr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCorrectionBatches_RetainsFindingPages(t *testing.T) {
	pages := make([]bundlePage, 12)
	images := make([]fileReference, 12)
	for i := range pages {
		pages[i] = bundlePage{Page: i + 1, Text: "synthetic"}
		images[i] = fileReference{SHA256: strings.Repeat("a", 64), Size: 1}
	}
	bundle := bundleContents{Vision: visionManifest{Code: "example", Version: "1", PDFSHA256: strings.Repeat("b", 64), Images: images}, Pages: pages, Manifest: []byte("manifest"), InputSHA256: strings.Repeat("c", 64)}
	var findings []checkFinding
	for _, n := range []int{12, 10, 9, 8, 7, 6, 5, 4, 2} {
		findings = append(findings, checkFinding{Page: n, Kind: "date", OCR: "a", PDF: "b", Note: "n", AffectsStructure: "no"})
	}
	findings = append(findings, checkFinding{Page: 2, Kind: "amount", OCR: "c", PDF: "d", Note: "n", AffectsStructure: "not_applicable"})
	data, files, err := encodeCorrectionBatches(strings.Repeat("d", 32), bundle, strings.Repeat("e", 64), strings.Repeat("f", 64), "terms", strings.Repeat("a", 64), findings)
	if err != nil {
		t.Fatal(err)
	}
	var got correctionBatches
	if err = json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Batches) != 2 || len(got.Batches[0].Pages) != 8 || len(got.Batches[1].Pages) != 1 || got.Batches[0].Pages[0].PhysicalPage != 2 || got.Batches[1].Pages[0].PhysicalPage != 12 {
		t.Fatalf("bad mapping: %s", data)
	}
	if len(files) != 2 || hashLine(files[1]) != got.Batches[0].Findings.SHA256 {
		t.Fatal("bad findings references")
	}
	var first []correctionFinding
	if err = json.Unmarshal(files[1], &first); err != nil {
		t.Fatal(err)
	}
	for i, finding := range first {
		if i > 0 && (finding.Page < first[i-1].Page || finding.Page == first[i-1].Page && finding.FindingSHA256 <= first[i-1].FindingSHA256) {
			t.Fatalf("unordered findings: %s", files[1])
		}
	}
	if len(first) != 9 || first[0].Page != 1 || first[1].Page != 1 || first[8].Page != 8 {
		t.Fatalf("invalid local pages: %s", files[1])
	}
	var last []correctionFinding
	if err = json.Unmarshal(files[2], &last); err != nil || len(last) != 1 || last[0].Page != 1 {
		t.Fatalf("bad final batch: %s %v", files[2], err)
	}
}
