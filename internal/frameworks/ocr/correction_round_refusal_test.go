package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (f *roundFixture) uncommittedRecheck(t *testing.T, reading string) string {
	t.Helper()
	run := f.exportRecheck(t, reading)
	parsed, _ := f.checkBatches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	for i, batch := range parsed.Batches {
		replies[i] = f.envelope(t, run, run, "corrected_check", i+1, roundResult(batch.Pages, map[int]roundFinding{1: {"article_label", "Section", "SECTION"}}))
	}
	f.writeCheck(t, run, "sol-model", replies, f.tick())
	published := filepath.Join(f.work, "ocr", "agent-bundles", "corrected_check", "*", run, "manifest.json")
	fired := interruptAtLedgerSync(t, f.correctedFixture, published, func() error { return errors.New("interrupted before append") })
	before := len(f.l.records)
	if _, err := f.importCheck(run, f.tick()); err == nil || !*fired || len(f.l.records) != before {
		t.Fatalf("interruption err=%v fired=%t records=%d/%d", err, *fired, len(f.l.records), before)
	}
	if f.l.failed {
		f.reopen(t, f.tick())
	}
	matches, err := filepath.Glob(published)
	if err != nil || len(matches) != 1 {
		t.Fatalf("published re-check bundle %v: %v", matches, err)
	}
	manifest, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	return hashLine(manifest)
}

func TestCorrectionRounds_RefusesBrokenBases(t *testing.T) {
	f := newRoundFixture(t)
	other := f.otherEdition(t)
	var err error
	c := f.firstRound(t)
	second, secondReading := f.correct(t, c.firstDigest)
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	prove := func() error {
		_, e := proofCorrection(f.l, second, f.visionKey, ocr, terms)
		return e
	}
	if err = prove(); err != nil {
		t.Fatal(err)
	}

	uncommitted := f.uncommittedRecheck(t, secondReading)
	if _, err = f.exportRound(t, uncommitted); err == nil || !strings.Contains(err.Error(), "source check not found") {
		t.Fatalf("exported from an uncommitted re-check: %v", err)
	}

	if _, err = resolveCorrectionBase(f.l, other.visionKey, other.vision, c.firstDigest, ocr, terms); err == nil || !strings.Contains(err.Error(), "corrected reading not found") {
		t.Fatalf("resolved another edition's base: %v", err)
	}
	handoff := strings.Repeat("7", 32)
	request, err := json.Marshal(correctionRequest{1, "other", f.version, "correction", c.firstDigest})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.work, "ocr", "handoff", handoff+".json"), request, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = exportCorrectionLocked(context.Background(), f.l, f.acceptanceRegistry(), "other", f.version, handoff, f.opts, f.tick()); err == nil || !strings.Contains(err.Error(), "corrected reading not found") {
		t.Fatalf("exported from another edition's base: %v", err)
	}

	edits := filepath.Join(f.work, "ocr", "agent-bundles", "correction", c.first.CorrectionKey, c.first.AgentRunID, "edits.jsonl")
	restore := mutateFile(t, edits, `"replacement":"Article 7a"`, `"replacement":"Article 7b"`)
	_, exportErr := f.exportRound(t, c.firstDigest)
	proofErr := prove()
	restore()
	if exportErr == nil || proofErr == nil {
		t.Fatalf("accepted a damaged base: export %v proof %v", exportErr, proofErr)
	}
	if err = prove(); err != nil {
		t.Fatalf("restored base: %v", err)
	}

	in, err := correctionInputFor(f.l, f.visionKey, f.vision, c.firstDigest, ocr, terms)
	if err != nil {
		t.Fatal(err)
	}
	checkAt, err := utcTime(c.firstCheck.At)
	if err != nil {
		t.Fatal(err)
	}
	if in.depth != 1 || in.proofSequence != c.firstCheck.Sequence || !in.inputAt.Equal(checkAt) {
		t.Fatalf("unexpected base input depth=%d sequence=%d at=%v", in.depth, in.proofSequence, in.inputAt)
	}
	path, err := agentBundlePath(f.l, second)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := readCorrectedBundleDirectory(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = verifyCorrectionBundle(f.l.id, second, in, bundle); err != nil {
		t.Fatal(err)
	}
	late := in
	late.proofSequence = second.Sequence
	if _, err = verifyCorrectionBundle(f.l.id, second, late, bundle); err == nil {
		t.Fatal("accepted a base re-check that does not precede the correction")
	}
	if _, err = correctedCheckInputFor(f.l, f.visionKey, f.vision, c.firstReading, c.first.Sequence, ocr, terms); err == nil {
		t.Fatal("accepted a re-check that precedes its correction")
	}

	before := len(f.l.records)
	mismatched, err := f.exportRound(t, c.firstDigest)
	if err != nil {
		t.Fatal(err)
	}
	f.answerRound(t, mismatched, f.tick())
	if err = os.WriteFile(filepath.Join(f.work, "ocr", "correction", mismatched, "batches", "1", "1.txt"), []byte(roundTexts()[0]), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.importAt(mismatched, f.tick()); err == nil || len(f.l.records) != before {
		t.Fatalf("imported a batch with Vision text: %v", err)
	}

	early, err := f.exportRound(t, c.firstDigest)
	if err != nil {
		t.Fatal(err)
	}
	f.answerRound(t, early, checkAt.Add(-time.Nanosecond))
	if _, err = f.importAt(early, f.tick()); err == nil || CorrectionImportPhase(err) != "receipts" || len(f.l.records) != before {
		t.Fatalf("accepted a receipt before the base re-check: %v", err)
	}
}
