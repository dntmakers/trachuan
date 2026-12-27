package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCorrectionImport_RejectsDependencyTamperingAtBarrier(t *testing.T) {
	for _, dependency := range []string{"source", "vision"} {
		t.Run(dependency, func(t *testing.T) {
			f := newCorrectionFixture(t, correctionTexts(1), []int{1})
			run, _ := f.validRun(t)
			var path string
			if dependency == "vision" {
				path = filepath.Join(f.work, "ocr", "vision", f.visionKey, "pages.jsonl")
			} else {
				matches, err := filepath.Glob(filepath.Join(f.work, "ocr", "agent-bundles", "vision_check", "*", "*", "check.json"))
				if err != nil || len(matches) != 1 {
					t.Fatalf("source check: %v %v", matches, err)
				}
				path = matches[0]
			}
			oldSync := syncFile
			t.Cleanup(func() { syncFile = oldSync })
			changed := false
			syncFile = func(file *os.File) error {
				if err := oldSync(file); err != nil {
					return err
				}
				published, err := filepath.Glob(filepath.Join(f.work, "ocr", "agent-bundles", "correction", "*", run, "manifest.json"))
				if err != nil || len(published) == 0 || changed {
					return err
				}
				a, e1 := file.Stat()
				b, e2 := f.l.file.Stat()
				if e1 == nil && e2 == nil && os.SameFile(a, b) {
					data, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					data[0] ^= 1
					changed = true
					return os.WriteFile(path, data, 0600)
				}
				return nil
			}
			before := len(f.l.records)
			_, err := f.importAt(run, f.sourceAt.Add(time.Hour))
			syncFile = oldSync
			if !changed || err == nil || len(f.l.records) != before {
				t.Fatalf("changed=%t err=%v records=%d want=%d", changed, err, len(f.l.records), before)
			}
		})
	}
}

func TestCorrectionImport_RejectsChangedManifestAfterAppend(t *testing.T) {
	f := newCorrectionFixture(t, correctionTexts(1), []int{1})
	run, _ := f.validRun(t)
	ledgerInfo, statErr := f.l.file.Stat()
	if statErr != nil {
		t.Fatal(statErr)
	}
	oldSync := syncFile
	t.Cleanup(func() { syncFile = oldSync })
	changed := false
	syncFile = func(file *os.File) error {
		if err := oldSync(file); err != nil {
			return err
		}
		info, err := file.Stat()
		if err != nil || changed || !os.SameFile(info, ledgerInfo) || info.Size() <= ledgerInfo.Size() {
			return err
		}
		matches, err := filepath.Glob(filepath.Join(f.work, "ocr", "agent-bundles", "correction", "*", run, "manifest.json"))
		if err != nil || len(matches) != 1 {
			return errors.New("missing published manifest")
		}
		data, err := os.ReadFile(matches[0])
		if err != nil {
			return err
		}
		var manifest correctionManifest
		if err = json.Unmarshal(data, &manifest); err != nil {
			return err
		}
		manifest.PagesSHA256 = strings.Repeat("a", 64)
		data, _, err = encodeCorrectionManifest(manifest)
		if err != nil {
			return err
		}
		changed = true
		return os.WriteFile(matches[0], data, 0600)
	}
	_, err := f.importAt(run, f.sourceAt.Add(time.Hour))
	syncFile = oldSync
	if !changed || err == nil {
		t.Fatalf("changed=%t err=%v", changed, err)
	}
	path := filepath.Join(f.work, "ocr", "handoff-results", run+".json")
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrote outcome after manifest changed: %v", err)
	}
}

func TestCorrectionImport_RecoversMissingSuccessHandoff(t *testing.T) {
	t.Parallel()
	f := newCorrectionFixture(t, correctionTexts(1), []int{1})
	run, _ := f.validRun(t)
	at := f.sourceAt.Add(time.Hour)
	want, err := f.importAt(run, at)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(f.work, "ocr", "handoff-results", run+".json")); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(f.work, "ocr", "correction", run)); err != nil {
		t.Fatal(err)
	}
	before := len(f.l.records)
	got, err := f.importAt(run, at)
	if err != nil || got != want || len(f.l.records) != before {
		t.Fatalf("recovery got=%+v want=%+v records=%d/%d err=%v", got, want, len(f.l.records), before, err)
	}
	outcome := f.outcome(t, run)
	if outcome.OutputKey == nil || *outcome.OutputKey != want.Key {
		t.Fatalf("missing success outcome: %+v", outcome)
	}
	if _, err = f.importAt(run, at); err == nil || len(f.l.records) != before {
		t.Fatal("accepted a completed run with an outcome")
	}
	if err = os.Remove(filepath.Join(f.work, "ocr", "handoff-results", run+".json")); err != nil {
		t.Fatal(err)
	}
	evidence := filepath.Join(f.work, "ocr", "correction-results", run, "correction.json")
	if err = os.WriteFile(evidence, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.importAt(run, at); err == nil || len(f.l.records) != before {
		t.Fatal("recovered an unproven completion")
	}
	if _, err = os.Lstat(filepath.Join(f.work, "ocr", "handoff-results", run+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrote outcome for unproven completion: %v", err)
	}
}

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
	if _, err = proofCorrection(f.l, records[0], f.visionKey, f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms); err != nil {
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
	t.Parallel()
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
