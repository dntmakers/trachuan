package ocr

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type roundSnapshot struct {
	source, firstReading, firstCheck, secondReading, secondCheck string
	second, secondRecheck                                        ledgerRecord
}

func (f *roundFixture) twoRounds(t *testing.T) roundSnapshot {
	t.Helper()
	var r roundSnapshot
	r.source = f.visionCheck(t, map[int]roundFinding{1: {"article_label", "Article 7", "Article 7a"}})
	_, r.firstReading = f.correct(t, r.source)
	_, r.firstCheck = f.recheck(t, r.firstReading, map[int]roundFinding{2: {"article_label", "section", "Section"}})
	r.second, r.secondReading = f.correct(t, r.firstCheck)
	r.secondRecheck, r.secondCheck = f.recheck(t, r.secondReading, nil)
	return r
}

func replayRefused(t *testing.T, s *sealedCorrection, out, want string) {
	t.Helper()
	_, err := ocrGateVersion(out, s.reg, testSealedBindings(t, out), nil, 2)
	if err == nil || !strings.Contains(err.Error(), "OCR snapshot integrity") || !strings.Contains(err.Error(), want) {
		t.Fatalf("want snapshot integrity error %q: %v", want, err)
	}
}

func rewriteSelection(t *testing.T, out string, pairs ...string) {
	t.Helper()
	path := filepath.Join(out, "ocr", "selection.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.NewReplacer(pairs...).Replace(string(data))
	if changed == string(data) {
		t.Fatal("selection unchanged")
	}
	if err = os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
}

func flipSealed(t *testing.T, out, name string) {
	t.Helper()
	path := filepath.Join(out, filepath.FromSlash(name))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 1
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCorrectionRounds_ReplaysTwoRoundSnapshot(t *testing.T) {
	t.Parallel()
	f := newRoundFixture(t)
	r := f.twoRounds(t)
	_, _, end, err := correctionTermsWindow(f.reg.OCRProviderTerms)
	if err != nil {
		t.Fatal(err)
	}
	f.clock = end.Add(24 * time.Hour)
	f.reopen(t, f.clock)
	if _, err = f.exportRound(t, r.secondCheck); err == nil || !strings.Contains(err.Error(), "terms window closed") {
		t.Fatalf("test clock is inside the correction terms window: %v", err)
	}
	s := f.sealCorrection(t, nil)
	assertSelected(t, s.row.correction, r.second, r.secondReading, r.firstCheck, r.secondCheck, nil)
	for _, path := range []string{"ocr/corrected/" + r.firstReading + "/edits.jsonl", "ocr/corrected/" + r.secondReading + "/replies/1.json", "ocr/check/" + r.source + "/check.json", "ocr/check/" + r.firstCheck + "/replies/1.json", "ocr/check/" + r.secondCheck + "/batches.json", "ocr/vision/" + s.vision + "/images/3.jpg"} {
		if _, ok := s.refs[path]; !ok {
			t.Errorf("missing sealed %s", path)
		}
	}
	ledger, err := os.ReadFile(filepath.Join(s.out, "ocr", "ledger.jsonl"))
	if err != nil || bytes.Count(ledger, []byte{'\n'}) != int(r.secondRecheck.Sequence)+1 {
		t.Fatalf("ledger prefix lines %d, re-check sequence %d: %v", bytes.Count(ledger, []byte{'\n'}), r.secondRecheck.Sequence, err)
	}
	moved := f.work + "-moved"
	if err = os.Rename(f.work, moved); err != nil {
		t.Fatal(err)
	}
	var decisions map[EditionKey]GateDecision
	synctest.Test(t, func(t *testing.T) {
		//nolint:forbidigo // advances the synctest bubble's virtual clock past the correction terms window; no real wait
		time.Sleep(time.Until(f.clock))
		if !time.Now().After(end) {
			t.Fatalf("bubble clock %v is inside the correction terms window", time.Now())
		}
		decisions, err = ocrGateVersion(s.out, s.reg, s.bound(), nil, 2)
	})
	if e := os.Rename(moved, f.work); e != nil {
		t.Fatal(e)
	}
	if err != nil {
		t.Fatalf("offline replay: %v", err)
	}
	if d := decisions[EditionKey{Code: f.code, Version: f.version}]; !d.Admitted || !d.Corrected || !slices.Equal(d.Pages, []string{"Article 7a section x", "Article 7 Section xx", "Article 7 section xxx"}) {
		t.Fatalf("replayed decision %+v", d)
	}
	t.Run("missing ancestor", func(t *testing.T) {
		out := copySealedOutput(t, s.out)
		if err := os.RemoveAll(filepath.Join(out, "ocr", "corrected", r.firstReading)); err != nil {
			t.Fatal(err)
		}
		replayRefused(t, s, out, "")
	})
	for _, name := range []string{"ocr/corrected/" + r.firstReading + "/edits.jsonl", "ocr/corrected/" + r.firstReading + "/replies/1.json", "ocr/check/" + r.firstCheck + "/replies/1.json", "ocr/check/" + r.firstCheck + "/check.json"} {
		t.Run("altered "+name, func(t *testing.T) {
			out := copySealedOutput(t, s.out)
			flipSealed(t, out, name)
			replayRefused(t, s, out, "")
		})
	}
	t.Run("duplicate re-check completion", func(t *testing.T) {
		out := copySealedOutput(t, s.out)
		path := filepath.Join(out, "ocr", "ledger.jsonl")
		sealed, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, appendDuplicate(t, sealed, r.secondRecheck), 0600); err != nil {
			t.Fatal(err)
		}
		replayRefused(t, s, out, "duplicate agent completion")
		if _, err = readSealedLedger(testSealedReader(t, out), f.l.id); err == nil || !strings.Contains(err.Error(), "duplicate agent completion") {
			t.Fatalf("sealed ledger read accepted a duplicate completion: %v", err)
		}
		live, err := io.ReadAll(io.NewSectionReader(f.l.file, 0, maxLedgerBytes))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = readLedger(appendDuplicate(t, live, r.secondRecheck), f.l.id, f.work, liveApprovalReader(f.work)); err == nil || !strings.Contains(err.Error(), "duplicate agent completion") {
			t.Fatalf("live ledger read accepted a duplicate completion: %v", err)
		}
	})
	t.Run("row source check", func(t *testing.T) {
		out := copySealedOutput(t, s.out)
		rewriteSelection(t, out, `"source_check_manifest_sha256":"`+r.firstCheck, `"source_check_manifest_sha256":"`+r.source)
		replayRefused(t, s, out, "selection source check mismatch")
	})
	t.Run("row re-check is a Vision check", func(t *testing.T) {
		out := copySealedOutput(t, s.out)
		rewriteSelection(t, out, `"check_manifest_sha256":"`+r.secondCheck, `"check_manifest_sha256":"`+r.source)
		replayRefused(t, s, out, "sealed corrected check mismatch")
	})
}

func TestCorrectionRounds_ReplaysIndependentVisionChecker(t *testing.T) {
	t.Parallel()
	f := newRoundFixture(t)
	r := f.twoRounds(t)
	api := f.claudeVisionCheck(t, f.tick())
	f.reg.Frameworks[0].OCR.Checkers = append([]registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: "synthetic-terms"}}, f.reg.Frameworks[0].OCR.Checkers...)
	s := f.sealCorrection(t, nil)
	if *s.row.Checker.ManifestSHA256 != api || api == r.source {
		t.Fatalf("independent checker %v", *s.row.Checker.ManifestSHA256)
	}
	assertSelected(t, s.row.correction, r.second, r.secondReading, r.firstCheck, r.secondCheck, nil)
	if _, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2); err != nil {
		t.Fatal(err)
	}
	out := copySealedOutput(t, s.out)
	flipSealed(t, out, "ocr/check/"+api+"/check.json")
	replayRefused(t, s, out, "")
}

func appendDuplicate(t *testing.T, data []byte, record ledgerRecord) []byte {
	t.Helper()
	lines := bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'})
	record.Sequence, record.Previous, record.AgentRunID = uint64(len(lines)), hashLine(lines[len(lines)-1]), randomRun(t)
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return append(append(bytes.Clone(data), encoded...), '\n')
}
