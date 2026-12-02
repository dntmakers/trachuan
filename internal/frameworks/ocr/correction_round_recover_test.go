package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func (f *roundFixture) interruptAfterAppend(t *testing.T, commit func(time.Time) error) ledgerRecord {
	t.Helper()
	oldSync := syncDirectory
	t.Cleanup(func() { syncDirectory = oldSync })
	before := len(f.l.records)
	syncDirectory = func(file *os.File) error {
		if len(f.l.records) > before {
			return errors.New("interrupted after append")
		}
		return oldSync(file)
	}
	err := commit(f.tick())
	syncDirectory = oldSync
	if err == nil || len(f.l.records) != before+1 {
		t.Fatalf("post-append interruption: %v, records %d/%d", err, len(f.l.records), before)
	}
	record := f.l.records[len(f.l.records)-1]
	if f.l.failed {
		f.reopen(t, f.tick())
	}
	return record
}

func (f *roundFixture) assertRecovered(t *testing.T, record ledgerRecord, recover func(string) (string, error)) {
	t.Helper()
	_, key, _ := agentCompletionOperation(record)
	if err := os.Remove(filepath.Join(f.work, "ocr", "handoff-results", record.AgentRunID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	before := len(f.l.records)
	got, err := recover(record.AgentRunID)
	if err != nil || got != key || len(f.l.records) != before {
		t.Fatalf("recovery key=%s want=%s records=%d/%d err=%v", got, key, len(f.l.records), before, err)
	}
	outcome := f.outcome(t, record.AgentRunID)
	if outcome.OutputKey == nil || *outcome.OutputKey != key || outcome.OutputManifestSHA256 == nil || len(outcome.FailedBatches) != 0 {
		t.Fatalf("unexpected outcome %+v", outcome)
	}
}

func (f *roundFixture) refuseDamagedRecovery(t *testing.T, c roundChain, run string, recover func(string) (string, error)) {
	t.Helper()
	outcome := filepath.Join(f.work, "ocr", "handoff-results", run+".json")
	if err := os.Remove(outcome); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	restore := mutateFile(t, filepath.Join(f.work, "ocr", "correction-results", c.first.AgentRunID, "edits.jsonl"), `"replacement":"Article 7a"`, `"replacement":"Article 7b"`)
	before := len(f.l.records)
	_, err := recover(run)
	restore()
	if err == nil || len(f.l.records) != before {
		t.Fatalf("recovered over damaged round one evidence: %v records %d/%d", err, len(f.l.records), before)
	}
	if _, err = os.Lstat(outcome); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrote an outcome over damaged round one evidence: %v", err)
	}
}

func (f *roundFixture) recoveredSecondRound(t *testing.T, c roundChain) (ledgerRecord, string) {
	t.Helper()
	options := failingOptions(t)
	run, err := f.exportRound(t, c.firstDigest)
	if err != nil {
		t.Fatal(err)
	}
	f.answerRound(t, run, f.tick())
	correction := f.interruptAfterAppend(t, func(at time.Time) error {
		_, e := f.importAt(run, at)
		return e
	})
	if correction.Kind != "ocr_correction" || correction.AgentRunID != run || correction.SourceCheckManifestSHA256 != c.firstDigest {
		t.Fatalf("unexpected committed record %+v", correction)
	}
	recoverCorrection := func(id string) (string, error) {
		result, e := importCorrectionWithLedger(context.Background(), f.l, f.reg, f.code, f.version, id, options, f.tick)
		return result.Key, e
	}
	f.refuseDamagedRecovery(t, c, run, recoverCorrection)
	f.assertRecovered(t, correction, recoverCorrection)
	_, reading, _ := f.correctionReading(t, correction)
	checkRun := f.exportRecheck(t, reading)
	parsed, _ := f.checkBatches(t, checkRun)
	replies := make([][]byte, len(parsed.Batches))
	for i, batch := range parsed.Batches {
		replies[i] = f.envelope(t, checkRun, checkRun, "corrected_check", i+1, roundResult(batch.Pages, map[int]roundFinding{1: {"article_label", "Section", "SECTION"}}))
	}
	f.writeCheck(t, checkRun, "sol-model", replies, f.tick())
	check := f.interruptAfterAppend(t, func(at time.Time) error {
		_, e := f.importCheck(checkRun, at)
		return e
	})
	if check.Kind != "agent_check" || check.CorrectedManifestSHA256 != reading {
		t.Fatalf("unexpected committed re-check %+v", check)
	}
	recoverCheck := func(id string) (string, error) {
		result, e := importAgentWithLedger(context.Background(), f.l, f.reg, f.code, f.version, id, options, f.tick)
		return result.Key, e
	}
	f.refuseDamagedRecovery(t, c, checkRun, recoverCheck)
	f.assertRecovered(t, check, recoverCheck)
	return correction, f.checkDigest(t, check)
}
