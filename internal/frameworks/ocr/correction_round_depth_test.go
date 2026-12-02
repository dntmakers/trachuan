package ocr

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func randomRun(t *testing.T) string {
	t.Helper()
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(id[:])
}

func (f *roundFixture) forceRound(t *testing.T, source string) (ledgerRecord, string) {
	t.Helper()
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	in, err := correctionInputWithin(f.l, f.visionKey, f.vision, source, ocr, terms, maxCorrectionDepth)
	if err != nil {
		t.Fatal(err)
	}
	run := randomRun(t)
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

func (f *roundFixture) forceRecheck(t *testing.T, manifest string) (ledgerRecord, string) {
	t.Helper()
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	in, err := correctedCheckInputWithin(f.l, f.visionKey, f.vision, manifest, uint64(len(f.l.records)), ocr, terms, maxCorrectionDepth+1)
	if err != nil {
		t.Fatal(err)
	}
	run := randomRun(t)
	batches, _, err := encodeReadingBatches(run, in.check.reading, in.check.recipeDigest, in.check.termsID, in.check.terms)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := f.l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = seq.publishReadingExport(run, in.check.reading, in.vision, batches); err != nil {
		t.Fatal(err)
	}
	parsed, _ := f.checkBatches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	for i, batch := range parsed.Batches {
		replies[i] = f.envelope(t, run, run, "corrected_check", i+1, roundResult(batch.Pages, nil))
	}
	f.writeCheck(t, run, "sol-model", replies, f.tick())
	handoff, err := readAgentHandoff(f.work, run, f.code, f.version)
	if err != nil {
		t.Fatal(err)
	}
	if err = prepareAgentHandoff(f.l, handoff); err != nil {
		t.Fatal(err)
	}
	state := &verifiedAgentState{handoff: handoff, identityVerified: true}
	plan := agentImportPlan{check: in.check, vision: in.vision, dependencies: func() error { return nil }, window: func(at time.Time) (time.Time, time.Time) {
		return boundReceiptWindow(in.termsStart, in.termsEnd, in.correctionAt, at)
	}}
	result, err := importPlanVerified(f.l, run, plan, f.tick, state)
	if err != nil {
		t.Fatal(err)
	}
	record := *agentCompletion(f.l, result.Key)
	return record, f.checkDigest(t, record)
}

func (f *roundFixture) copyBundle(t *testing.T, out, kind, digest string, record ledgerRecord) {
	t.Helper()
	path, err := agentBundlePath(f.l, record)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range readTree(t, path) {
		target := filepath.Join(out, "ocr", kind, digest, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *roundFixture) writeLedgerPrefix(t *testing.T, out string, last uint64) {
	t.Helper()
	ledger, err := io.ReadAll(io.NewSectionReader(f.l.file, 0, maxLedgerBytes))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(ledger, []byte{'\n'})
	if err = os.WriteFile(filepath.Join(out, "ocr", "ledger.jsonl"), bytes.Join(lines[:last+1], nil), 0600); err != nil {
		t.Fatal(err)
	}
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
	fourthRecheck, fourthCheck := f.forceRecheck(t, fourthReading)
	out := copySealedOutput(t, s.out)
	f.copyBundle(t, out, "corrected", fourthReading, fourth)
	f.copyBundle(t, out, "check", fourthCheck, fourthRecheck)
	f.writeLedgerPrefix(t, out, fourthRecheck.Sequence)
	rewriteSelection(t, out, thirdReading, fourthReading, secondCheck, thirdCheck, thirdCheck, fourthCheck)
	replayRefused(t, s, out, "exceeds 3 corrections")
}
