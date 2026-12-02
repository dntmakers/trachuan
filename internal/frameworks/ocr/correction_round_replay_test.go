package ocr

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	f := newRoundFixture(t)
	r := f.twoRounds(t)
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
	decisions, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2)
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

func (f *roundFixture) forceRound(t *testing.T, source string) (ledgerRecord, string) {
	t.Helper()
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	in, err := correctionInputWithin(f.l, f.visionKey, f.vision, source, ocr, terms, maxCorrectionDepth)
	if err != nil {
		t.Fatal(err)
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	run := hex.EncodeToString(id[:])
	recipe, recipeDigest, err := encodeCorrectionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	batches, findings, err := encodeCorrectionBatches(run, in.baseBundle(), source, recipeDigest, correctionTermsID, in.termsDigest, in.findings)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := f.l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = seq.publishCorrection(run, f.visionKey, f.vision, in.pages, recipe, batches, findings); err != nil {
		t.Fatal(err)
	}
	f.answerRound(t, run, f.tick())
	handoff, err := readCorrectionHandoff(f.work, run, f.code, f.version)
	if err != nil {
		t.Fatal(err)
	}
	if err = prepareAgentHandoff(f.l, handoff); err != nil {
		t.Fatal(err)
	}
	state := &verifiedAgentState{handoff: handoff, identityVerified: true}
	if _, err = importCorrectionVerified(f.l, run, in, state, f.tick, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	record, manifest, _ := f.correctionReading(t, records[len(records)-1])
	if record.AgentRunID != run {
		t.Fatal("missing forced correction record")
	}
	return record, manifest
}

func TestCorrectionRounds_ReplayDepthBound(t *testing.T) {
	f := newRoundFixture(t)
	source := f.visionCheck(t, map[int]roundFinding{1: {"article_label", "Article 7", "Article 7a"}})
	_, first := f.correct(t, source)
	_, firstCheck := f.recheck(t, first, map[int]roundFinding{1: {"article_label", "section", "Section"}})
	_, second := f.correct(t, firstCheck)
	_, secondCheck := f.recheck(t, second, map[int]roundFinding{1: {"article_label", "Section", "SECTION"}})
	third, thirdReading := f.correct(t, secondCheck)
	_, thirdCheck := f.recheck(t, thirdReading, map[int]roundFinding{2: {"date", "7", "8"}})
	s := f.sealCorrection(t, nil)
	assertSelected(t, s.row.correction, third, thirdReading, secondCheck, thirdCheck, []string{"Article 7a SECTION x", "Article 7 section xx", "Article 7 section xxx"})
	if _, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2); err != nil {
		t.Fatalf("depth three replay: %v", err)
	}
	fourth, fourthReading := f.forceRound(t, thirdCheck)
	out := copySealedOutput(t, s.out)
	path, err := agentBundlePath(f.l, fourth)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range readTree(t, path) {
		target := filepath.Join(out, "ocr", "corrected", fourthReading, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ledger, err := io.ReadAll(io.NewSectionReader(f.l.file, 0, maxLedgerBytes))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(ledger, []byte{'\n'})
	if err = os.WriteFile(filepath.Join(out, "ocr", "ledger.jsonl"), bytes.Join(lines[:fourth.Sequence+1], nil), 0600); err != nil {
		t.Fatal(err)
	}
	rewriteSelection(t, out, thirdReading, fourthReading, secondCheck, thirdCheck, `"check_manifest_sha256":"`+thirdCheck, `"check_manifest_sha256":"`+secondCheck)
	replayRefused(t, s, out, "exceeds 3 corrections")
}
