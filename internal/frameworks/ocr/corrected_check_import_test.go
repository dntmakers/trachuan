package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCorrectedCheckImport_EndToEnd(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, true)
	run, replies := f.cleanRun(t)
	parsed, batches := f.checkBatches(t, run)
	at := f.at.Add(2 * time.Minute)
	result, err := f.importCheck(run, at)
	if err != nil {
		t.Fatal(err)
	}
	records := f.checkRecords()
	if len(records) != 1 {
		t.Fatalf("expected one corrected check record, got %d", len(records))
	}
	record := records[0]
	key, err := (agentCheckerKey{CorrectedManifest: f.manifest, Recipe: parsed.RecipeSHA256, Terms: parsed.TermsSHA256, ModelID: "sol-model"}).digest()
	if err != nil || record.AgentRunID != run || record.CheckKey != key || result.Key != key || record.CorrectedManifestSHA256 != f.manifest || record.TermsID != correctionTermsID || record.At != at.Format(time.RFC3339Nano) || record.Sequence <= f.correction.Sequence {
		t.Fatalf("unexpected record %+v key %s: %v", record, key, err)
	}
	if result.Verdict != "clean" || result.Pages != 10 || result.Findings != 0 {
		t.Fatalf("unexpected result %+v", result)
	}
	bundlePath := filepath.Join(f.work, "ocr", "agent-bundles", "corrected_check", key, run)
	bundle := readTree(t, bundlePath)
	evidence := readTree(t, filepath.Join(f.work, "ocr", "agent-results", run))
	manifest := bundle["manifest.json"]
	prefix := `{"schema_version":3,"code":"` + f.code + `","version":"` + f.version + `","pdf_sha256":"` + f.vision.Vision.PDFSHA256 + `","corrected_manifest_sha256":"` + f.manifest + `","recipe":`
	if !strings.HasPrefix(string(manifest), prefix) || len(bundle) != 6 || len(evidence) != 4 || !bytes.Equal(bundle["check.json"], evidence["check.json"]) || !bytes.Equal(evidence["batches.json"], batches) || !bytes.Equal(evidence["replies/2.json"], replies[1]) {
		t.Fatalf("unexpected bundle %s %d %d", manifest, len(bundle), len(evidence))
	}
	if !strings.HasPrefix(string(evidence["check.json"]), `{"schema_version":2,"run_id":"`+run+`","check_key":"`+key+`","input_sha256":"`+parsed.InputSHA256+`"`) {
		t.Fatalf("unexpected evidence %s", evidence["check.json"])
	}
	queue, err := os.ReadFile(filepath.Join(f.work, "ocr", "review", hashLine(manifest)+".json"))
	if err != nil || !bytes.Contains(queue, []byte(`"findings":[]`)) {
		t.Fatalf("review queue %s: %v", queue, err)
	}
	if _, err = os.Lstat(filepath.Join(f.work, "ocr", "agent", run)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("export remains: %v", err)
	}
	outcome := f.outcome(t, run)
	if outcome.Operation != "corrected_check" || outcome.OutputKey == nil || *outcome.OutputKey != key || outcome.OutputManifestSHA256 == nil || *outcome.OutputManifestSHA256 != hashLine(manifest) || outcome.Verdict == nil || *outcome.Verdict != "clean" || outcome.FindingCount == nil || *outcome.FindingCount != 0 || outcome.InputManifestSHA256 != f.manifest || !slices.Equal(outcome.BatchPageCounts, []int{8, 2}) || outcome.FailedBatches == nil || len(outcome.FailedBatches) != 0 {
		t.Fatalf("unexpected outcome %+v", outcome)
	}
	f.reopen(t, at)
	bound, err := f.proveCheck(f.checkRecords()[0])
	if err != nil || bound.binding.CheckManifestSHA256 != hashLine(manifest) || bound.result.Verdict != "clean" || len(bound.result.Coverage) != 10 {
		t.Fatalf("proof after reopen %+v: %v", bound, err)
	}
	if _, err = f.importCheck(run, at); err == nil {
		t.Fatal("accepted a completed run")
	}
}

func TestCorrectedCheckImport_ReplyBindings(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, true)
	other := strings.Repeat("9", 32)
	for name, reply := range map[string]func(string) []byte{
		"batch":      func(run string) []byte { return f.envelope(t, run, run, "corrected_check", 2, cleanCheckResult(8)) },
		"run":        func(run string) []byte { return f.envelope(t, run, other, "corrected_check", 1, cleanCheckResult(8)) },
		"operation":  func(run string) []byte { return f.envelope(t, run, run, "vision_check", 1, cleanCheckResult(8)) },
		"correction": func(run string) []byte { return f.envelope(t, run, run, "correction", 1, cleanCheckResult(8)) },
		"vision reading": func(run string) []byte {
			_, recipe, err := encodeAgentCheckerRecipe()
			if err != nil {
				t.Fatal(err)
			}
			vision, _, err := encodeAgentBatches(run, f.vision, recipe, agentTermsID, strings.Repeat("a", 64))
			if err != nil {
				t.Fatal(err)
			}
			binding, err := encodeReplyBinding(run, "corrected_check", vision, 1)
			if err != nil {
				t.Fatal(err)
			}
			return []byte(`{"binding":` + string(binding) + `,"result":` + cleanCheckResult(8) + `}`)
		},
		"bare result": func(string) []byte { return []byte(cleanCheckResult(8)) },
		"bad result":  func(run string) []byte { return f.envelope(t, run, run, "corrected_check", 1, cleanCheckResult(7)) },
	} {
		t.Run(name, func(t *testing.T) {
			run := f.exportCheck(t)
			replies := [][]byte{reply(run), f.envelope(t, run, run, "corrected_check", 2, cleanCheckResult(2))}
			f.writeCheck(t, run, "sol-model", replies, f.at.Add(time.Minute))
			before := len(f.l.records)
			if _, err := f.importCheck(run, f.at.Add(time.Hour)); err == nil || len(f.l.records) != before {
				t.Fatalf("accepted a mismatched reply: %v", err)
			}
			if outcome := f.outcome(t, run); outcome.OutputKey != nil || !slices.Equal(outcome.FailedBatches, []int{1}) {
				t.Fatalf("unexpected outcome %+v", outcome)
			}
		})
	}
}

func TestCorrectedCheckImport_MissingReceiptsFailEveryBatch(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, true)
	for name, receipts := range map[string]*[]byte{"missing": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			run := f.exportCheck(t)
			f.writeCheck(t, run, "sol-model", [][]byte{f.envelope(t, run, run, "corrected_check", 1, cleanCheckResult(8)), f.envelope(t, run, run, "corrected_check", 2, cleanCheckResult(2))}, f.at.Add(time.Minute))
			path := filepath.Join(f.work, "ocr", "agent", run, "receipts.jsonl")
			var err error
			if receipts == nil {
				err = os.Remove(path)
			} else {
				err = os.WriteFile(path, *receipts, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			before := len(f.l.records)
			if _, err = f.importCheck(run, f.at.Add(time.Hour)); err == nil || len(f.l.records) != before {
				t.Fatalf("accepted a run without receipts: %v", err)
			}
			if outcome := f.outcome(t, run); !slices.Equal(outcome.FailedBatches, []int{1, 2}) {
				t.Fatalf("unexpected outcome %+v", outcome)
			}
		})
	}
}

func TestCorrectedCheckImport_ReceiptWindow(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	for name, tc := range map[string]struct {
		dispatched, at time.Time
		ok             bool
	}{
		"before correction": {f.at.Add(-time.Nanosecond), f.at.Add(time.Hour), false},
		"after import":      {f.at.Add(2 * time.Hour), f.at.Add(time.Hour), false},
		"at correction":     {f.at, f.at.Add(time.Hour), true},
	} {
		t.Run(name, func(t *testing.T) {
			run := f.exportCheck(t)
			f.writeCheck(t, run, name, [][]byte{f.envelope(t, run, run, "corrected_check", 1, cleanCheckResult(1))}, tc.dispatched)
			before := len(f.l.records)
			_, err := f.importCheck(run, tc.at)
			if (err == nil) != tc.ok || (len(f.l.records) == before) == tc.ok {
				t.Fatalf("err=%v records=%d/%d", err, len(f.l.records), before)
			}
			if !tc.ok && !slices.Equal(f.outcome(t, run).FailedBatches, []int{1}) {
				t.Fatalf("unexpected outcome %+v", f.outcome(t, run))
			}
		})
	}
}

func TestCorrectedCheckImport_EditionVerdicts(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, true)
	missing := strings.Replace(cleanCheckResult(8), `{"page":1,"readable":true,"missing_text":false}`, `{"page":1,"readable":true,"missing_text":true}`, 1)
	missing = strings.Replace(missing, `"findings":[]`, `"findings":[{"page":1,"kind":"missing_text","ocr":"","pdf":"Heading","note":"synthetic","affects_structure":"yes"}]`, 1)
	wrong := strings.Replace(cleanCheckResult(2), `"wrong_document":false`, `"wrong_document":true`, 1)
	for _, tc := range []struct {
		model, first, second, verdict string
		findings                      int
	}{
		{"model-missing", missing, cleanCheckResult(2), "flagged", 1},
		{"model-wrong", cleanCheckResult(8), wrong, "rejected", 0},
	} {
		run := f.exportCheck(t)
		f.writeCheck(t, run, tc.model, [][]byte{f.envelope(t, run, run, "corrected_check", 1, tc.first), f.envelope(t, run, run, "corrected_check", 2, tc.second)}, f.at.Add(time.Minute))
		result, err := f.importCheck(run, f.at.Add(time.Hour))
		if err != nil || result.Verdict != tc.verdict || result.Findings != tc.findings {
			t.Fatalf("%s: result %+v: %v", tc.model, result, err)
		}
		outcome := f.outcome(t, run)
		queue, err := os.ReadFile(filepath.Join(f.work, "ocr", "review", *outcome.OutputManifestSHA256+".json"))
		if err != nil || *outcome.Verdict != tc.verdict {
			t.Fatalf("%s: review queue %s outcome %+v: %v", tc.model, queue, outcome, err)
		}
		var document reviewDocument
		if err = json.Unmarshal(queue, &document); err != nil || len(document.Findings) != tc.findings {
			t.Fatalf("%s: review queue %s: %v", tc.model, queue, err)
		}
	}
}

func interruptAtLedgerSync(t *testing.T, f *correctedFixture, published string, action func() error) *bool {
	t.Helper()
	oldSync := syncFile
	t.Cleanup(func() { syncFile = oldSync })
	fired := false
	syncFile = func(file *os.File) error {
		if err := oldSync(file); err != nil {
			return err
		}
		matches, err := filepath.Glob(published)
		if err != nil || len(matches) == 0 || fired {
			return err
		}
		a, e1 := file.Stat()
		b, e2 := f.l.file.Stat()
		if e1 == nil && e2 == nil && os.SameFile(a, b) {
			fired = true
			return action()
		}
		return nil
	}
	return &fired
}

func TestCorrectedCheckImport_RejectsCorrectionTamperingAtBarrier(t *testing.T) {
	f := newCorrectedFixture(t, false)
	run, _ := f.cleanRun(t)
	edits := filepath.Join(f.work, "ocr", "correction-results", f.correction.AgentRunID, "edits.jsonl")
	fired := interruptAtLedgerSync(t, f, filepath.Join(f.work, "ocr", "agent-bundles", "corrected_check", "*", run, "manifest.json"), func() error {
		data, err := os.ReadFile(edits)
		if err != nil {
			return err
		}
		return os.WriteFile(edits, bytes.Replace(data, []byte(`"replacement":"8"`), []byte(`"replacement":"9"`), 1), 0600)
	})
	before := len(f.l.records)
	if _, err := f.importCheck(run, f.at.Add(time.Hour)); !*fired || err == nil || len(f.l.records) != before {
		t.Fatalf("fired=%t err=%v records=%d/%d", *fired, err, len(f.l.records), before)
	}
}

func TestCorrectedCheckImport_InterruptedBeforeAppend(t *testing.T) {
	f := newCorrectedFixture(t, false)
	first, _ := f.cleanRun(t)
	at := f.at.Add(time.Hour)
	bundles := filepath.Join(f.work, "ocr", "agent-bundles", "corrected_check")
	fired := interruptAtLedgerSync(t, f, filepath.Join(bundles, "*", "*", "manifest.json"), func() error { return errors.New("interrupted before append") })
	before := len(f.l.records)
	if _, err := f.importCheck(first, at); err == nil || !*fired || len(f.l.records) != before {
		t.Fatalf("interruption err=%v records=%d/%d", err, len(f.l.records), before)
	}
	if _, err := os.Stat(filepath.Join(f.work, "ocr", "agent-results", first, "check.json")); err != nil {
		t.Fatalf("interruption left no unreferenced evidence: %v", err)
	}
	if f.l.failed {
		f.reopen(t, at)
	}
	if outcome := f.outcome(t, first); outcome.OutputKey != nil || outcome.FailedBatches == nil || len(outcome.FailedBatches) != 0 {
		t.Fatalf("unexpected interrupted outcome: %+v", outcome)
	}
	second, _ := f.cleanRun(t)
	result, err := f.importCheck(second, at)
	if err != nil {
		t.Fatal(err)
	}
	records := f.checkRecords()
	if len(records) != 1 || records[0].AgentRunID != second || records[0].CheckKey != result.Key {
		t.Fatalf("unexpected records: %+v", records)
	}
	if entries, e := os.ReadDir(filepath.Join(bundles, result.Key)); e != nil || len(entries) != 2 {
		t.Fatalf("expected both run directories under the key: %v %v", entries, e)
	}
	if _, err = f.proveCheck(records[0]); err != nil {
		t.Fatal(err)
	}
	third, _ := f.cleanRun(t)
	before = len(f.l.records)
	if _, err = f.importCheck(third, at); err == nil || len(f.l.records) != before {
		t.Fatal("accepted a second completion for one checker key")
	}
	if _, err = os.Lstat(filepath.Join(f.work, "ocr", "agent-results", third)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("duplicate key published evidence: %v", err)
	}
	if _, err = f.importCheck(second, at); err == nil || len(f.l.records) != before {
		t.Fatal("accepted a duplicate run")
	}
}
