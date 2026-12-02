package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f *roundFixture) writeCraftedRun(t *testing.T, run, source string) {
	t.Helper()
	text := fileReference{SHA256: hashLine([]byte(roundTexts()[0])), Size: int64(len(roundTexts()[0]))}
	findings := fileReference{SHA256: strings.Repeat("a", 64), Size: 2}
	batches := correctionBatches{SchemaVersion: 2, RunID: run, Code: f.code, Version: f.version, PDFSHA256: f.vision.Vision.PDFSHA256, VisionManifestSHA256: hashLine(f.vision.Manifest), SourceCheckManifestSHA256: source, InputSHA256: strings.Repeat("b", 64), RecipeSHA256: strings.Repeat("c", 64), TermsID: correctionTermsID, TermsSHA256: strings.Repeat("d", 64), Batches: []correctionBatch{{Batch: 1, Pages: []agentBatchPage{{PhysicalPage: 1, Image: f.vision.Vision.Images[0], Text: text}}, Findings: findings}}}
	raw, err := json.Marshal(batches)
	if err != nil {
		t.Fatal(err)
	}
	h, err := newCorrectionHandoff(batches)
	if err != nil {
		t.Fatal(err)
	}
	handoff, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.work, "ocr", "correction", run)
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"batches.json": raw, "handoff.json": handoff} {
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCorrectionRounds_RecoversAndLimitsDepth(t *testing.T) {
	f := newRoundFixture(t)
	c := f.firstRound(t)
	second, secondDigest := f.recoveredSecondRound(t, c)
	third, thirdReading := f.correct(t, secondDigest)
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	for want, record := range map[int]ledgerRecord{1: c.first, 2: second, 3: third} {
		bound, err := proofCorrection(f.l, record, f.visionKey, ocr, terms)
		if err != nil || bound.depth != want {
			t.Fatalf("depth %d proof: %+v %v", want, bound, err)
		}
	}
	if bound, _ := proofCorrection(f.l, third, f.visionKey, ocr, terms); bound.pages[0].Text != "Article 7a SECTION x" || bound.pages[1].Text != "Article 8 section xx" {
		t.Fatalf("depth three reading %+v", bound.pages)
	}
	_, thirdDigest := f.recheck(t, thirdReading, map[int]roundFinding{1: {"article_label", "SECTION", "Sect"}})
	entries, err := os.ReadDir(filepath.Join(f.work, "ocr", "correction"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.exportRound(t, thirdDigest); err == nil || !strings.Contains(err.Error(), "exceeds 3 corrections") {
		t.Fatalf("exported a fourth correction: %v", err)
	}
	if after, e := os.ReadDir(filepath.Join(f.work, "ocr", "correction")); e != nil || len(after) != len(entries) {
		t.Fatalf("refused export published batches: %v", e)
	}
	if _, err = resolveCorrectionBase(f.l, f.visionKey, f.vision, thirdDigest, ocr, terms); err == nil || !strings.Contains(err.Error(), "exceeds 3 corrections") {
		t.Fatalf("resolved a fourth base: %v", err)
	}
	run := strings.Repeat("9", 32)
	f.writeCraftedRun(t, run, thirdDigest)
	before := len(f.l.records)
	if _, err = f.importAt(run, f.tick()); err == nil || !strings.Contains(err.Error(), "exceeds 3 corrections") || len(f.l.records) != before {
		t.Fatalf("imported a fourth correction: %v records %d/%d", err, len(f.l.records), before)
	}
}
