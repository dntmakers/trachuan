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

func correctionFindingPages() []int { return []int{1, 3, 4, 5, 6, 7, 8, 9, 10} }

func TestCorrectionImport_EndToEnd(t *testing.T) {
	texts := correctionTexts(10)
	f := newCorrectionFixture(t, texts, correctionFindingPages())
	run, replies := f.validRun(t)
	if _, err := os.Lstat(filepath.Join(f.work, "ocr", "handoff-results")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fresh work root has handoff results: %v", err)
	}
	parsed, batches := f.batches(t, run)
	if len(parsed.Batches) != 2 || len(parsed.Batches[0].Pages) != 8 || len(parsed.Batches[1].Pages) != 1 || parsed.Batches[0].Pages[1].PhysicalPage != 3 || parsed.Batches[1].Pages[0].PhysicalPage != 10 {
		t.Fatalf("unexpected batches: %s", batches)
	}
	at := f.sourceAt.Add(2 * time.Hour)
	result, err := f.importAt(run, at)
	if err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	if len(records) != 1 {
		t.Fatalf("expected one correction record, got %d", len(records))
	}
	record := records[0]
	if record.AgentRunID != run || record.CorrectionKey != result.Key || record.ModelID != "sol-model" || record.VisionManifestSHA256 != hashLine(f.vision.Manifest) || record.SourceCheckManifestSHA256 != f.source || record.TermsID != correctionTermsID || record.At != at.Format(time.RFC3339Nano) || record.Sequence != uint64(len(f.l.records)-1) {
		t.Fatalf("unexpected record: %+v", record)
	}
	if result.Pages != 10 || result.Edits != 9 {
		t.Fatalf("unexpected result: %+v", result)
	}
	bundlePath := filepath.Join(f.work, "ocr", "agent-bundles", "correction", result.Key, run)
	evidencePath := filepath.Join(f.work, "ocr", "correction-results", run)
	for _, name := range []string{"manifest.json", "recipe.json", "correction.json", "batches.json", "edits.jsonl", "replies/1.json", "replies/2.json"} {
		if _, err = readOCRPrivateFile(filepath.Join(bundlePath, name), 16*1024*1024); err != nil {
			t.Fatalf("bundle member %s: %v", name, err)
		}
	}
	for _, name := range []string{"manifest.json", "recipe.json", "pages.jsonl", "images"} {
		if _, err = os.Lstat(filepath.Join(bundlePath, name)); err == nil && name != "manifest.json" && name != "recipe.json" {
			t.Fatalf("bundle holds %s", name)
		}
		if _, err = os.Lstat(filepath.Join(evidencePath, name)); err == nil {
			t.Fatalf("evidence holds %s", name)
		}
	}
	for i, reply := range replies {
		got, readErr := os.ReadFile(filepath.Join(evidencePath, "replies", []string{"1.json", "2.json"}[i]))
		if readErr != nil || !bytes.Equal(got, reply) {
			t.Fatalf("evidence reply %d: %v", i+1, readErr)
		}
	}
	edits, err := os.ReadFile(filepath.Join(bundlePath, "edits.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(edits), "\n"), "\n")
	if len(lines) != 9 || !strings.HasPrefix(lines[0], `{"page":1,"finding_sha256":"`) || !strings.HasSuffix(lines[0], `","start":8,"end":9,"replacement":"8"}`) || !strings.HasPrefix(lines[1], `{"page":3,`) || !strings.HasPrefix(lines[8], `{"page":10,`) {
		t.Fatalf("unexpected edits: %s", edits)
	}
	evidence, err := os.ReadFile(filepath.Join(evidencePath, "correction.json"))
	if err != nil || hashLine(evidence) != record.Evidence {
		t.Fatalf("evidence digest: %v", err)
	}
	var decoded correctionEvidence
	if err = json.Unmarshal(evidence, &decoded); err != nil || decoded.RunID != run || decoded.CorrectionKey != result.Key || decoded.BatchesSHA256 != hashLine(batches) || len(decoded.Receipts) != 2 || decoded.Receipts[1].Batch != 2 {
		t.Fatalf("unexpected evidence: %s %v", evidence, err)
	}
	if !strings.HasPrefix(string(evidence), `{"schema_version":1,"run_id":"`+run+`","correction_key":"`) {
		t.Fatalf("evidence key order: %s", evidence)
	}
	manifest, err := os.ReadFile(filepath.Join(bundlePath, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(manifest), `{"schema_version":1,"code":"`+f.code+`","version":"`+f.version+`","pdf_sha256":"`) {
		t.Fatalf("manifest key order: %s", manifest)
	}
	outcome := f.outcome(t, run)
	if outcome.Operation != "correction" || outcome.OutputKey == nil || *outcome.OutputKey != result.Key || outcome.OutputManifestSHA256 == nil || *outcome.OutputManifestSHA256 != hashLine(manifest) || outcome.FailedBatches == nil || len(outcome.FailedBatches) != 0 || outcome.Verdict != nil || outcome.FindingCount != nil || outcome.DroppedEqual != nil || outcome.InputManifestSHA256 != f.source || !slices.Equal(outcome.BatchPageCounts, []int{8, 1}) {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	bound, err := proofCorrection(f.l, record, f.visionKey, f.reg.Frameworks[0].OCR.Checkers, f.reg.OCRProviderTerms)
	if err != nil {
		t.Fatal(err)
	}
	if bound.manifestSHA256 != hashLine(manifest) || len(bound.pages) != 10 || bound.pages[0].Text != "Article 8 section x" || bound.pages[1].Text != texts[1] || bound.pages[9].Text != "Article 8 section xxxxxxxxxx" || bound.pages[0].ImageSHA256 != f.vision.Pages[0].ImageSHA256 {
		t.Fatalf("unexpected proof pages: %+v", bound.pages)
	}
	if _, err = f.importAt(run, at); err == nil {
		t.Fatal("accepted a completed run")
	}
}

func TestCorrectionImport_ReplyBindings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*testing.T, *correctionFixture, string, [][]byte) [][]byte
		failed []int
	}{
		{"swapped across batches", func(t *testing.T, f *correctionFixture, run string, replies [][]byte) [][]byte {
			first := f.reply(t, run, run, "correction", 2, f.edits(t, run, 1, "7", "8"))
			second := f.reply(t, run, run, "correction", 1, f.edits(t, run, 2, "7", "8"))
			return [][]byte{first, second}
		}, []int{1, 2}},
		{"other run", func(t *testing.T, f *correctionFixture, run string, replies [][]byte) [][]byte {
			replies[1] = f.reply(t, run, strings.Repeat("9", 32), "correction", 2, f.edits(t, run, 2, "7", "8"))
			return replies
		}, []int{2}},
		{"other operation", func(t *testing.T, f *correctionFixture, run string, replies [][]byte) [][]byte {
			replies[0] = f.reply(t, run, run, "corrected_check", 1, f.edits(t, run, 1, "7", "8"))
			return replies
		}, []int{1}},
		{"invalid edit in one batch", func(t *testing.T, f *correctionFixture, run string, replies [][]byte) [][]byte {
			replies[1] = f.reply(t, run, run, "correction", 2, f.edits(t, run, 2, "7", "7"))
			return replies
		}, []int{2}},
		{"missing reply", func(t *testing.T, f *correctionFixture, run string, replies [][]byte) [][]byte {
			replies[0] = nil
			return replies
		}, []int{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCorrectionFixture(t, correctionTexts(10), correctionFindingPages())
			run, replies := f.validRun(t)
			replies = tc.mutate(t, f, run, replies)
			receipts := []correctionReceipt{{"sol-model", f.sourceAt.Add(time.Minute)}, {"sol-model", f.sourceAt.Add(time.Minute)}}
			f.write(t, run, replies, receipts)
			before := len(f.l.records)
			if _, err := f.importAt(run, f.sourceAt.Add(time.Hour)); err == nil {
				t.Fatal("accepted invalid replies")
			}
			assertNoCorrectionPublication(t, f, run, before)
			if got := f.outcome(t, run).FailedBatches; !slices.Equal(got, tc.failed) {
				t.Fatalf("failed batches %v, want %v", got, tc.failed)
			}
		})
	}
}

func assertNoCorrectionPublication(t *testing.T, f *correctionFixture, run string, before int) {
	t.Helper()
	if len(f.l.records) != before || len(f.correctionRecords()) != 0 {
		t.Fatal("failed import wrote the ledger")
	}
	for _, path := range []string{filepath.Join(f.work, "ocr", "correction-results", run), filepath.Join(f.work, "ocr", "agent-bundles", "correction")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed import published %s: %v", path, err)
		}
	}
}

func TestCorrectionImport_ReceiptWindowAndModel(t *testing.T) {
	for _, tc := range []struct {
		name     string
		receipts func(*correctionFixture, time.Time) []correctionReceipt
		failed   []int
		accept   bool
	}{
		{"before input completion", func(f *correctionFixture, at time.Time) []correctionReceipt {
			return []correctionReceipt{{"sol-model", f.sourceAt.Add(-time.Nanosecond)}, {"sol-model", f.sourceAt}}
		}, []int{1}, false},
		{"after the import record", func(f *correctionFixture, at time.Time) []correctionReceipt {
			return []correctionReceipt{{"sol-model", f.sourceAt}, {"sol-model", at.Add(time.Nanosecond)}}
		}, []int{2}, false},
		{"mixed model IDs", func(f *correctionFixture, at time.Time) []correctionReceipt {
			return []correctionReceipt{{"sol-model", f.sourceAt}, {"other-model", f.sourceAt}}
		}, nil, false},
		{"inclusive bounds", func(f *correctionFixture, at time.Time) []correctionReceipt {
			return []correctionReceipt{{"sol-model", f.sourceAt}, {"sol-model", at}}
		}, []int{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCorrectionFixture(t, correctionTexts(10), correctionFindingPages())
			run, replies := f.validRun(t)
			at := f.sourceAt.Add(time.Hour)
			f.write(t, run, replies, tc.receipts(f, at))
			before := len(f.l.records)
			_, err := f.importAt(run, at)
			if tc.accept {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("accepted invalid receipts")
			}
			assertNoCorrectionPublication(t, f, run, before)
			outcome := f.outcome(t, run)
			if tc.failed == nil && outcome.FailedBatches != nil || tc.failed != nil && !slices.Equal(outcome.FailedBatches, tc.failed) {
				t.Fatalf("failed batches %v, want %v", outcome.FailedBatches, tc.failed)
			}
		})
	}
}

func TestCorrectionImport_NoEffectiveEdit(t *testing.T) {
	f := newCorrectionFixture(t, correctionTexts(10), correctionFindingPages())
	run := f.export(t)
	replies := [][]byte{f.reply(t, run, run, "correction", 1, ""), f.reply(t, run, run, "correction", 2, "")}
	f.write(t, run, replies, []correctionReceipt{{"sol-model", f.sourceAt}, {"sol-model", f.sourceAt}})
	before := len(f.l.records)
	if _, err := f.importAt(run, f.sourceAt.Add(time.Hour)); err == nil {
		t.Fatal("accepted a run with no effective edit")
	}
	assertNoCorrectionPublication(t, f, run, before)
	outcome := f.outcome(t, run)
	if outcome.FailedBatches == nil || len(outcome.FailedBatches) != 0 || outcome.OutputKey != nil {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	if _, err := f.importAt(run, f.sourceAt.Add(time.Hour)); err == nil {
		t.Fatal("retried a run with a terminal outcome")
	}
}

func TestCorrectionImport_EmptyBatchAmongEdits(t *testing.T) {
	f := newCorrectionFixture(t, correctionTexts(10), correctionFindingPages())
	run := f.export(t)
	replies := [][]byte{f.reply(t, run, run, "correction", 1, ""), f.reply(t, run, run, "correction", 2, f.edits(t, run, 2, "7", "8"))}
	f.write(t, run, replies, []correctionReceipt{{"sol-model", f.sourceAt}, {"sol-model", f.sourceAt}})
	result, err := f.importAt(run, f.sourceAt.Add(time.Hour))
	if err != nil || result.Edits != 1 {
		t.Fatalf("omitted findings: %+v %v", result, err)
	}
}
