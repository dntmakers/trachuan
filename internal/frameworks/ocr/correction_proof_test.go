package ocr

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func committedCorrection(t *testing.T, multipleBatches bool) (*correctionFixture, ledgerRecord) {
	t.Helper()
	pages, findings := correctionTexts(1), []int{1}
	if multipleBatches {
		pages, findings = correctionTexts(10), correctionFindingPages()
	}
	f := newCorrectionFixture(t, pages, findings)
	run, _ := f.validRun(t)
	if _, err := f.importAt(run, f.sourceAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	if len(records) != 1 {
		t.Fatal("missing correction record")
	}
	return f, records[0]
}

func (f *correctionFixture) proof(record ledgerRecord) error {
	_, err := proofCorrection(f.l, record, f.visionKey, f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms)
	return err
}

func replaceInFile(t *testing.T, path, old, replacement string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(old)) {
		t.Fatalf("%s lacks %q", path, old)
	}
	if err = os.WriteFile(path, bytes.Replace(data, []byte(old), []byte(replacement), 1), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCorrectionProof_RefusesTampering(t *testing.T) {
	t.Parallel()
	for name, tamper := range map[string]func(*testing.T, *correctionFixture, ledgerRecord){
		"bundle receipts": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			for _, path := range []string{filepath.Join(f.work, "ocr", "agent-bundles", "correction", r.CorrectionKey, r.AgentRunID, "correction.json"), filepath.Join(f.work, "ocr", "correction-results", r.AgentRunID, "correction.json")} {
				replaceInFile(t, path, `"model_id":"sol-model","sha256"`, `"model_id":"sol-modeL","sha256"`)
			}
		},
		"bundle reply": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			replaceInFile(t, filepath.Join(f.work, "ocr", "agent-bundles", "correction", r.CorrectionKey, r.AgentRunID, "replies", "1.json"), `"after":"8"`, `"after":"9"`)
		},
		"live evidence reply": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			replaceInFile(t, filepath.Join(f.work, "ocr", "correction-results", r.AgentRunID, "replies", "2.json"), `"after":"8"`, `"after":"9"`)
		},
		"edit rows": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			replaceInFile(t, filepath.Join(f.work, "ocr", "agent-bundles", "correction", r.CorrectionKey, r.AgentRunID, "edits.jsonl"), `"replacement":"8"`, `"replacement":"9"`)
		},
		"page digest": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			replaceInFile(t, filepath.Join(f.work, "ocr", "agent-bundles", "correction", r.CorrectionKey, r.AgentRunID, "manifest.json"), `"pages_sha256":"`, `"pages_sha256":"0`)
		},
		"source check": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			matches, err := filepath.Glob(filepath.Join(f.work, "ocr", "agent-bundles", "vision_check", "*", "*", "check.json"))
			if err != nil || len(matches) != 1 {
				t.Fatalf("source check: %v %v", matches, err)
			}
			replaceInFile(t, matches[0], `"verdict":"flagged"`, `"verdict":"clean"`)
		},
		"vision": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			replaceInFile(t, filepath.Join(f.work, "ocr", "vision", f.visionKey, "pages.jsonl"), `Article 7 section x"`, `Article 9 section x"`)
		},
		"live evidence parent permissions": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			if err := os.Chmod(filepath.Join(f.work, "ocr", "correction-results"), 0755); err != nil {
				t.Fatal(err)
			}
		},
		"missing live evidence": func(t *testing.T, f *correctionFixture, r ledgerRecord) {
			if err := os.RemoveAll(filepath.Join(f.work, "ocr", "correction-results", r.AgentRunID)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, record := committedCorrection(t, name == "live evidence reply")
			if err := f.proof(record); err != nil {
				t.Fatalf("control proof: %v", err)
			}
			tamper(t, f, record)
			if err := f.proof(record); err == nil {
				t.Fatal("accepted tampered correction")
			}
		})
	}
}

func TestCorrectionProof_RefusesWrongBindings(t *testing.T) {
	t.Parallel()
	f, record := committedCorrection(t, false)
	if _, err := proofCorrection(f.l, record, strings.Repeat("f", 64), f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms); err == nil {
		t.Fatal("accepted another edition's Vision key")
	}
	if _, err := proofCorrection(f.l, record, f.visionKey, nil, f.reg.OCRProviderTerms); err == nil {
		t.Fatal("accepted an unregistered source checker")
	}
	altered := record
	altered.ModelID = "other-model"
	if err := f.proof(altered); err == nil {
		t.Fatal("accepted a record that is not in the ledger")
	}
	for _, r := range f.l.records {
		if r.Kind == "agent_check" {
			if err := f.proof(r); err == nil {
				t.Fatal("accepted a Vision check record")
			}
		}
	}
}

func TestCorrectionProof_RecomputesForgedRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		mutate func(*testing.T, *correctionFixture, string, *correctionInput, *correctionOutput)
		accept bool
	}{
		{"control", func(*testing.T, *correctionFixture, string, *correctionInput, *correctionOutput) {}, true},
		{"edit rows", func(t *testing.T, f *correctionFixture, run string, in *correctionInput, o *correctionOutput) {
			o.edits = bytes.Replace(o.edits, []byte(`"replacement":"8"`), []byte(`"replacement":"9"`), 1)
		}, false},
		{"page digest", func(t *testing.T, f *correctionFixture, run string, in *correctionInput, o *correctionOutput) {
			o.evidence.PagesSHA256 = strings.Repeat("0", 64)
		}, false},
		{"receipt time", func(t *testing.T, f *correctionFixture, run string, in *correctionInput, o *correctionOutput) {
			o.evidence.Receipts[0].DispatchedAt = f.t0.Format(time.RFC3339Nano)
		}, false},
		{"model", func(t *testing.T, f *correctionFixture, run string, in *correctionInput, o *correctionOutput) {
			o.model = "other-model"
		}, false},
		{"edition", func(t *testing.T, f *correctionFixture, run string, in *correctionInput, o *correctionOutput) {
			in.vision.Vision.Code = "other"
		}, false},
		{"reply bound to another run", func(t *testing.T, f *correctionFixture, run string, in *correctionInput, o *correctionOutput) {
			reply := f.reply(t, run, strings.Repeat("9", 32), "correction", 2, f.edits(t, run, 2, "7", "8"))
			o.replies[1] = reply
			ref := fileReference{SHA256: hashLine(reply), Size: int64(len(reply))}
			o.evidence.Replies[1] = ref
			o.evidence.Receipts[1].SHA256, o.evidence.Receipts[1].Size = ref.SHA256, ref.Size
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages, findings := correctionTexts(1), []int{1}
			if tc.name == "reply bound to another run" {
				pages, findings = correctionTexts(10), correctionFindingPages()
			}
			f := newCorrectionFixture(t, pages, findings)
			run, _ := f.validRun(t)
			at := f.sourceAt.Add(time.Hour)
			input, err := importCorrectionInputs(context.Background(), f.l, f.reg, f.code, f.version, f.source, f.opts)
			if err != nil {
				t.Fatal(err)
			}
			batches, replies, receipts, err := readCorrectionRun(f.work, run, input)
			if err != nil {
				t.Fatal(err)
			}
			output, err := computeCorrection(input, run, batches, replies, receipts, at, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			files := input
			tc.mutate(t, f, run, &files, &output)
			recipe, recipeDigest, err := encodeCorrectionRecipe()
			if err != nil || len(recipe) == 0 {
				t.Fatal(err)
			}
			output.evidence.Edits = fileReference{SHA256: hashLine(output.edits), Size: int64(len(output.edits))}
			output.key, err = (correctionKey{VisionManifest: output.evidence.VisionManifestSHA256, SourceCheckManifest: output.evidence.SourceCheckManifestSHA256, Recipe: recipeDigest, Terms: input.termsDigest, ModelID: output.model, Edits: hashLine(output.edits)}).digest()
			if err != nil {
				t.Fatal(err)
			}
			output.evidence.CorrectionKey = output.key
			if output.evidenceBytes, err = encodeCorrectionEvidence(output.evidence); err != nil {
				t.Fatal(err)
			}
			record := correctionRecordFor(input, output, at)
			seq, err := f.l.beginWriteSequence()
			if err != nil {
				t.Fatal(err)
			}
			record.RunID, record.Previous, record.Sequence = f.l.runID, f.l.head, uint64(len(f.l.records))
			evidence, bundle, err := correctionBundleFiles(f.l, files, output, record)
			if err != nil {
				t.Fatal(err)
			}
			if err = seq.publishAgentResult("correction", run, output.key, evidence, bundle, record, func() error { return nil }); err != nil {
				t.Fatal(err)
			}
			err = f.proof(f.l.records[len(f.l.records)-1])
			if tc.accept != (err == nil) {
				t.Fatalf("accept=%v err=%v", tc.accept, err)
			}
		})
	}
}
