package ocr

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func (f *roundFixture) exportedTexts(t *testing.T, dir string, pages []agentBatchPage) map[int]string {
	t.Helper()
	texts := map[int]string{}
	for j, page := range pages {
		data, err := os.ReadFile(filepath.Join(dir, strconv.Itoa(j+1)+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		texts[page.PhysicalPage] = string(data)
	}
	return texts
}

func (f *roundFixture) assertVisionBaseExport(t *testing.T, run, source string) {
	t.Helper()
	_, raw := f.batches(t, run)
	_, recipe, err := encodeCorrectionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	terms, _ := captureTerm(f.reg.OCRProviderTerms, correctionTermsID, "coding-agents")
	findings := []checkFinding{{Page: 1, Kind: "article_label", OCR: "Article 7", PDF: "Article 7a", Note: "synthetic", AffectsStructure: "not_applicable"}}
	want, _, err := encodeCorrectionBatches(run, f.vision, source, recipe, correctionTermsID, terms, findings)
	if err != nil || !bytes.Equal(raw, want) {
		t.Fatalf("Vision base batches changed:\n%s\n%s\n%v", raw, want, err)
	}
	parsed, _ := f.batches(t, run)
	texts := f.exportedTexts(t, filepath.Join(f.work, "ocr", "correction", run, "batches", "1"), parsed.Batches[0].Pages)
	if parsed.InputSHA256 != f.vision.InputSHA256 || parsed.InputSHA256 != framedInputDigest(f.jpegs, roundTexts()) || len(texts) != 1 || texts[1] != roundTexts()[0] {
		t.Fatalf("Vision base members changed: %+v %v", parsed, texts)
	}
}

func TestCorrectionRounds_SecondRoundUsesCorrectedBase(t *testing.T) {
	f := newRoundFixture(t)
	source := f.visionCheck(t, map[int]roundFinding{1: {"article_label", "Article 7", "Article 7a"}})
	first, err := f.exportRound(t, source)
	if err != nil {
		t.Fatal(err)
	}
	f.assertVisionBaseExport(t, first, source)
	c := f.completeFirstRound(t, first)
	base := []string{"Article 7a section x", "Article 7 section xx", "Article 7 section xxx"}
	run, err := f.exportRound(t, c.firstDigest)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := f.batches(t, run)
	if parsed.VisionManifestSHA256 != hashLine(f.vision.Manifest) || parsed.SourceCheckManifestSHA256 != c.firstDigest || parsed.InputSHA256 != framedInputDigest(f.jpegs, base) || len(parsed.Batches) != 1 {
		t.Fatalf("unexpected batches %+v", parsed)
	}
	texts := f.exportedTexts(t, filepath.Join(f.work, "ocr", "correction", run, "batches", "1"), parsed.Batches[0].Pages)
	if len(texts) != 2 || texts[1] != base[0] || texts[2] != base[1] {
		t.Fatalf("exported texts %v", texts)
	}
	f.answerRound(t, run, f.tick())
	if _, err = f.importAt(run, f.tick()); err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	second := records[len(records)-1]
	if second.AgentRunID != run || second.SourceCheckManifestSHA256 != c.firstDigest || second.VisionManifestSHA256 != hashLine(f.vision.Manifest) || second.Sequence <= c.firstCheck.Sequence {
		t.Fatalf("unexpected record %+v", second)
	}
	path, err := agentBundlePath(f.l, second)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := readCorrectedBundleDirectory(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows []correctionEditRow
	for _, line := range bytes.Split(bytes.TrimSuffix(bundle.edits, []byte{'\n'}), []byte{'\n'}) {
		var row correctionEditRow
		if err = json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		row.FindingSHA256 = ""
		rows = append(rows, row)
	}
	if !slices.Equal(rows, []correctionEditRow{{Page: 1, Start: 11, End: 18, Replacement: "Section"}, {Page: 2, Start: 8, End: 9, Replacement: "8"}}) {
		t.Fatalf("edits do not address the base: %+v", rows)
	}
	derived := []string{"Article 7a Section x", "Article 8 section xx", "Article 7 section xxx"}
	bound, err := proofCorrection(f.l, second, f.visionKey, f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms)
	if err != nil || !slices.Equal(pageTexts(bound.pages), derived) || bound.depth != 2 {
		t.Fatalf("derived reading %+v: %v", bound, err)
	}
	_, reading, _ := f.correctionReading(t, second)
	checkRun := f.exportRecheck(t, reading)
	checkParsed, _ := f.checkBatches(t, checkRun)
	checkTexts := f.exportedTexts(t, filepath.Join(f.work, "ocr", "agent", checkRun, "batches", "1"), checkParsed.Batches[0].Pages)
	if checkParsed.InputSHA256 != framedInputDigest(f.jpegs, derived) || !slices.Equal([]string{checkTexts[1], checkTexts[2], checkTexts[3]}, derived) {
		t.Fatalf("re-check did not export the round two reading: %+v %v", checkParsed, checkTexts)
	}
	check, digest := f.answerRecheck(t, checkRun, map[int]roundFinding{1: {"article_label", "Section", "SECTION"}})
	if check.CorrectedManifestSHA256 != reading || !validHex(digest, 64) {
		t.Fatalf("unexpected re-check %+v", check)
	}
	f.assertChainReadersFailClosed(t, c.firstCheck, c.firstDigest)
}
