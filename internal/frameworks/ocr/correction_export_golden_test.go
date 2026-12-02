package ocr

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func goldenCorrectionInputs() (bundleContents, []checkFinding) {
	texts := []string{"Article 7 section x", "Article 7 section xx", "Article 7 section xxx"}
	pages := make([]bundlePage, len(texts))
	images := make([]fileReference, len(texts))
	for i, text := range texts {
		images[i] = fileReference{SHA256: strings.Repeat(string(rune('a'+i)), 64), Size: int64(100 + i)}
		pages[i] = bundlePage{Page: i + 1, Text: text, ImageSHA256: images[i].SHA256}
	}
	vision := bundleContents{Vision: visionManifest{Code: "example", Version: "1", PDFSHA256: strings.Repeat("d", 64), Images: images}, Pages: pages, Manifest: []byte(`{"synthetic":"vision manifest"}`), InputSHA256: strings.Repeat("e", 64)}
	findings := []checkFinding{
		{Page: 3, Kind: "date", OCR: "7", PDF: "8", Note: "synthetic", AffectsStructure: "not_applicable"},
		{Page: 1, Kind: "article_label", OCR: "Article 7", PDF: "Article 7a", Note: "synthetic", AffectsStructure: "not_applicable"},
	}
	return vision, findings
}

func TestCorrectionBatches_VisionBaseGolden(t *testing.T) {
	vision, findings := goldenCorrectionInputs()
	base := correctionBase{pages: vision.Pages, inputSHA256: vision.InputSHA256}
	data, _, err := encodeCorrectionBatches(strings.Repeat("1", 32), base.bundle(vision), strings.Repeat("2", 64), strings.Repeat("3", 64), correctionTermsID, strings.Repeat("4", 64), findings)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/correction_batches_vision.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, bytes.TrimSuffix(want, []byte{'\n'})) {
		t.Fatalf("Vision base batches changed:\n%s\nwant\n%s", data, want)
	}
}
