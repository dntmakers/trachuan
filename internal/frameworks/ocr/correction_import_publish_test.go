package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCorrectionImport_InterruptedBeforeAppend(t *testing.T) {
	f := newCorrectionFixture(t, correctionTexts(10), correctionFindingPages())
	first, replies := f.validRun(t)
	at := f.sourceAt.Add(time.Hour)
	bundles := filepath.Join(f.work, "ocr", "agent-bundles", "correction")
	oldSyncFile := syncFile
	t.Cleanup(func() { syncFile = oldSyncFile })
	interrupted := false
	syncFile = func(file *os.File) error {
		if err := oldSyncFile(file); err != nil {
			return err
		}
		published, err := filepath.Glob(filepath.Join(bundles, "*", "*", "manifest.json"))
		if err != nil || len(published) == 0 || interrupted {
			return err
		}
		actual, e1 := file.Stat()
		ledgerInfo, e2 := f.l.file.Stat()
		if e1 == nil && e2 == nil && os.SameFile(actual, ledgerInfo) {
			interrupted = true
			return errors.New("interrupted before append")
		}
		return nil
	}
	before := len(f.l.records)
	if _, err := f.importAt(first, at); err == nil {
		t.Fatal("expected interruption")
	}
	syncFile = oldSyncFile
	if len(f.l.records) != before || len(f.correctionRecords()) != 0 {
		t.Fatal("interrupted import appended a record")
	}
	if _, err := os.Stat(filepath.Join(f.work, "ocr", "correction-results", first, "correction.json")); err != nil {
		t.Fatalf("interruption left no unreferenced evidence: %v", err)
	}
	if f.l.failed {
		var err error
		managed, work := f.l.lock.path, f.work
		if err = f.l.Close(); err != nil {
			t.Fatal(err)
		}
		if f.l, err = openLedgerAt(managed, work, at); err != nil {
			t.Fatal(err)
		}
	}
	if outcome := f.outcome(t, first); outcome.OutputKey != nil || outcome.FailedBatches == nil || len(outcome.FailedBatches) != 0 {
		t.Fatalf("unexpected interrupted outcome: %+v", outcome)
	}
	second := f.export(t)
	parsed, _ := f.batches(t, second)
	secondReplies := make([][]byte, len(parsed.Batches))
	for i := range parsed.Batches {
		secondReplies[i] = f.reply(t, second, second, "correction", i+1, f.edits(t, second, i+1, "7", "8"))
	}
	if len(secondReplies) != len(replies) {
		t.Fatal("unexpected second export")
	}
	f.write(t, second, secondReplies, []correctionReceipt{{"sol-model", at}, {"sol-model", at}})
	result, err := f.importAt(second, at)
	if err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	if len(records) != 1 || records[0].AgentRunID != second || records[0].CorrectionKey != result.Key {
		t.Fatalf("unexpected records: %+v", records)
	}
	entries, err := os.ReadDir(filepath.Join(bundles, result.Key))
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected both run directories under the key: %v %v", entries, err)
	}
	if _, err = proofCorrection(f.l, records[0], f.visionKey, f.reg.Frameworks[0].OCR.Checkers, f.reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
	third := f.export(t)
	thirdReplies := [][]byte{f.reply(t, third, third, "correction", 1, f.edits(t, third, 1, "7", "8")), f.reply(t, third, third, "correction", 2, f.edits(t, third, 2, "7", "8"))}
	f.write(t, third, thirdReplies, []correctionReceipt{{"sol-model", at}, {"sol-model", at}})
	before = len(f.l.records)
	if _, err = f.importAt(third, at); err == nil {
		t.Fatal("accepted a second completion for one correction key")
	}
	if len(f.l.records) != before {
		t.Fatal("duplicate key wrote the ledger")
	}
	if _, err = os.Lstat(filepath.Join(f.work, "ocr", "correction-results", third)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("duplicate key published evidence: %v", err)
	}
	if _, err = f.importAt(second, at); err == nil {
		t.Fatal("accepted a duplicate run")
	}
}

func TestCorrectionImport_UsedRunRefused(t *testing.T) {
	f := newCorrectionFixture(t, correctionTexts(10), correctionFindingPages())
	run, _ := f.validRun(t)
	if err := os.MkdirAll(filepath.Join(f.work, "ocr", "correction-results", run), 0700); err != nil {
		t.Fatal(err)
	}
	before := len(f.l.records)
	if _, err := f.importAt(run, f.sourceAt.Add(time.Hour)); err == nil {
		t.Fatal("accepted a run with existing evidence")
	}
	if len(f.l.records) != before {
		t.Fatal("refused run wrote the ledger")
	}
}
