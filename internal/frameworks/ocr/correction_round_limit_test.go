package ocr

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

type limitChain struct {
	source   string
	records  []ledgerRecord
	readings []string
	checks   []string
}

func limitWord(round int) string {
	if round == 0 {
		return "section"
	}
	return "section" + strconv.Itoa(round)
}

func (f *roundFixture) limitChain(t *testing.T, depth int) limitChain {
	t.Helper()
	c := limitChain{source: f.visionCheck(t, map[int]roundFinding{1: {"date", limitWord(0), limitWord(1)}})}
	source := c.source
	for round := 1; round <= depth; round++ {
		record, reading := f.correct(t, source)
		_, check := f.recheck(t, reading, map[int]roundFinding{1: {"date", limitWord(round), limitWord(round + 1)}})
		c.records, c.readings = append(c.records, record), append(c.readings, reading)
		c.checks = append(c.checks, check)
		source = check
	}
	return c
}

func TestCorrectionRounds_DepthLimit(t *testing.T) {
	t.Parallel()
	if maxCorrectionDepth != 6 {
		t.Fatalf("correction chain limit %d, the design allows six corrections", maxCorrectionDepth)
	}
	exceeds := fmt.Sprintf("correction chain exceeds %d corrections", maxCorrectionDepth)
	f := newRoundFixture(t)
	c := f.limitChain(t, maxCorrectionDepth)
	last := c.checks[maxCorrectionDepth-1]
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	t.Run("proof at every depth", func(t *testing.T) {
		for i, record := range c.records {
			bound, err := proofCorrection(f.l, record, f.visionKey, ocr, terms)
			if err != nil || bound.depth != i+1 || bound.pages[0].Text != "Article 7 "+limitWord(i+1)+" x" {
				t.Fatalf("depth %d proof: %+v %v", i+1, bound, err)
			}
		}
	})
	s := f.sealCorrection(t, nil)
	t.Run("replay at the limit", func(t *testing.T) {
		assertSelected(t, s.row.correction, c.records[maxCorrectionDepth-1], c.readings[maxCorrectionDepth-1], c.checks[maxCorrectionDepth-2], last, nil)
		decisions, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2)
		if d := decisions[EditionKey{Code: f.code, Version: f.version}]; err != nil || !d.Corrected || d.Pages[0] != "Article 7 "+limitWord(maxCorrectionDepth)+" x" {
			t.Fatalf("depth %d replay: %+v %v", maxCorrectionDepth, d, err)
		}
	})
	t.Run("export over the limit", func(t *testing.T) {
		entries, err := os.ReadDir(filepath.Join(f.work, "ocr", "correction"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.exportRound(t, last); err == nil || !strings.Contains(err.Error(), exceeds) {
			t.Fatalf("exported correction %d: %v", maxCorrectionDepth+1, err)
		}
		if after, e := os.ReadDir(filepath.Join(f.work, "ocr", "correction")); e != nil || len(after) != len(entries) {
			t.Fatalf("refused export published batches: %v", e)
		}
	})
	t.Run("resolver over the limit", func(t *testing.T) {
		if _, err := resolveCorrectionBase(f.l, f.visionKey, f.vision, last, ocr, terms); err == nil || !strings.Contains(err.Error(), exceeds) {
			t.Fatalf("resolved base for correction %d: %v", maxCorrectionDepth+1, err)
		}
	})
	t.Run("import over the limit", func(t *testing.T) {
		run := strings.Repeat("9", 32)
		f.writeCraftedRun(t, run, last)
		before := len(f.l.records)
		if _, err := f.importAt(run, f.tick()); err == nil || !strings.Contains(err.Error(), exceeds) || len(f.l.records) != before {
			t.Fatalf("imported correction %d: %v records %d/%d", maxCorrectionDepth+1, err, len(f.l.records), before)
		}
	})
	t.Run("replay over the limit", func(t *testing.T) {
		over, overReading := f.forceRound(t, last)
		overRecheck, overCheck := f.forceRecheck(t, overReading)
		out := copySealedOutput(t, s.out)
		f.copyBundle(t, out, "corrected", overReading, over)
		f.copyBundle(t, out, "check", overCheck, overRecheck)
		f.writeLedgerPrefix(t, out, overRecheck.Sequence)
		rewriteSelection(t, out, c.readings[maxCorrectionDepth-1], overReading, c.checks[maxCorrectionDepth-2], last, last, overCheck)
		replayRefused(t, s, out, exceeds)
	})
}
