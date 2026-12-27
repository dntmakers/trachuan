package ocr

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func committedCorrectedCheck(t *testing.T) (*correctedFixture, ledgerRecord) {
	t.Helper()
	f := newCorrectedFixture(t, false)
	run, _ := f.cleanRun(t)
	if _, err := f.importCheck(run, f.at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	records := f.checkRecords()
	if len(records) != 1 {
		t.Fatal("missing corrected check record")
	}
	return f, records[0]
}

func mutateFile(t *testing.T, path, old, replacement string) func() {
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
	return func() {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCorrectedCheckProof_RefusesTampering(t *testing.T) {
	t.Parallel()
	f, r := committedCorrectedCheck(t)
	if _, err := f.proveCheck(r); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(f.work, "ocr", "agent-bundles", "corrected_check", r.CheckKey, r.AgentRunID)
	live := filepath.Join(f.work, "ocr", "agent-results", r.AgentRunID)
	correction := filepath.Join(f.work, "ocr", "correction-results", f.correction.AgentRunID)
	for name, tamper := range map[string]func(*testing.T) func(){
		"bundle reply": func(t *testing.T) func() {
			return mutateFile(t, filepath.Join(bundle, "replies", "1.json"), `"readable":true`, `"readable":false`)
		},
		"live reply": func(t *testing.T) func() {
			return mutateFile(t, filepath.Join(live, "replies", "1.json"), `"readable":true`, `"readable":false`)
		},
		"receipts in both copies": func(t *testing.T) func() {
			a := mutateFile(t, filepath.Join(bundle, "check.json"), `"model_id":"sol-model","sha256"`, `"model_id":"sol-modeL","sha256"`)
			b := mutateFile(t, filepath.Join(live, "check.json"), `"model_id":"sol-model","sha256"`, `"model_id":"sol-modeL","sha256"`)
			return func() { a(); b() }
		},
		"batches": func(t *testing.T) func() {
			return mutateFile(t, filepath.Join(bundle, "batches.json"), `"schema_version":2`, `"schema_version":3`)
		},
		"corrected manifest": func(t *testing.T) func() {
			return mutateFile(t, filepath.Join(bundle, "manifest.json"), f.manifest, hashLine(f.vision.Manifest))
		},
		"correction edits": func(t *testing.T) func() {
			return mutateFile(t, filepath.Join(correction, "edits.jsonl"), `"replacement":"8"`, `"replacement":"9"`)
		},
		"vision text": func(t *testing.T) func() {
			return mutateFile(t, filepath.Join(f.work, "ocr", "vision", f.visionKey, "pages.jsonl"), `Article 7 section x"`, `Article 9 section x"`)
		},
		"live evidence parent permissions": func(t *testing.T) func() {
			parent := filepath.Dir(live)
			if err := os.Chmod(parent, 0755); err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := os.Chmod(parent, 0700); err != nil {
					t.Fatal(err)
				}
			}
		},
		"missing live evidence": func(t *testing.T) func() {
			moved := live + ".moved"
			if err := os.Rename(live, moved); err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := os.Rename(moved, live); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			restore := tamper(t)
			_, err := f.proveCheck(r)
			restore()
			if err == nil {
				t.Fatal("proof accepted tampering")
			}
			if _, err = f.proveCheck(r); err != nil {
				t.Fatalf("restored proof: %v", err)
			}
		})
	}
	for name, forged := range map[string]func(ledgerRecord) ledgerRecord{
		"other reading": func(x ledgerRecord) ledgerRecord { x.CorrectedManifestSHA256 = hashLine(f.vision.Manifest); return x },
		"terms":         func(x ledgerRecord) ledgerRecord { x.TermsID = agentTermsID; return x },
		"vision check":  func(x ledgerRecord) ledgerRecord { x.CorrectedManifestSHA256 = ""; return x },
	} {
		if _, err := f.proveCheck(forged(r)); err == nil {
			t.Fatalf("%s: proof accepted a forged record", name)
		}
	}
}

func TestCorrectedCheckProof_RequiresCorrectionFirst(t *testing.T) {
	t.Parallel()
	f, r := committedCorrectedCheck(t)
	visionDigest := hashLine(f.vision.Manifest)
	if _, err := correctionForManifest(f.l, visionDigest, f.manifest, f.correction.Sequence); err == nil {
		t.Fatal("found a correction recorded at or after the check boundary")
	}
	if found, err := correctionForManifest(f.l, visionDigest, f.manifest, f.correction.Sequence+1); err != nil || found != f.correction {
		t.Fatalf("correction lookup: %+v %v", found, err)
	}
	checkers, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	in, err := correctedCheckInputFor(f.l, f.visionKey, f.vision, f.manifest, r.Sequence, checkers, terms)
	if err != nil {
		t.Fatal(err)
	}
	path, err := agentBundlePath(f.l, r)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := readBundleDirectory(path, "check")
	if err != nil {
		t.Fatal(err)
	}
	members, err := readAgentCheckMembers(nil, path, bundle.Check)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = verifyCorrectedCheckBundle(f.l.id, r, in, bundle, members); err != nil {
		t.Fatal(err)
	}
	in.correction.Sequence = r.Sequence
	if _, err = verifyCorrectedCheckBundle(f.l.id, r, in, bundle, members); err == nil {
		t.Fatal("accepted a check recorded before its correction")
	}
	in.correction.Sequence, in.correctionAt = f.correction.Sequence, f.at.Add(2*time.Hour)
	if _, err = verifyCorrectedCheckBundle(f.l.id, r, in, bundle, members); err == nil {
		t.Fatal("accepted receipts dated before the correction completed")
	}
}

func TestCorrectedCheckImport_CleansOnlyTheRunsExport(t *testing.T) {
	t.Parallel()
	f, r := committedCorrectedCheck(t)
	parent := filepath.Join(f.work, "ocr", "agent")
	cleanup := filepath.Join(parent, ".cleanup-"+r.AgentRunID)
	other := f.exportCheck(t)
	if err := os.Rename(filepath.Join(parent, other), cleanup); err != nil {
		t.Fatal(err)
	}
	if err := cleanupCompletedAgentExports(f.l); err == nil {
		t.Fatal("cleanup accepted another run's export")
	}
	if _, err := os.Stat(filepath.Join(cleanup, "batches.json")); err != nil {
		t.Fatalf("another run's export was removed: %v", err)
	}
	if err := os.RemoveAll(cleanup); err != nil {
		t.Fatal(err)
	}
	batches, err := os.ReadFile(filepath.Join(f.work, "ocr", "agent-results", r.AgentRunID, "batches.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string]map[string][]byte{
		"partial with descriptor": {"batches.json": batches, "batches/1/reply.json": []byte("{}")},
		"descriptor removed last": {},
	} {
		if err = os.MkdirAll(filepath.Join(cleanup, "batches", "1"), 0700); err != nil {
			t.Fatal(err)
		}
		for path, data := range files {
			if err = os.WriteFile(filepath.Join(cleanup, path), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err = cleanupCompletedAgentExports(f.l); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err = os.Lstat(cleanup); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: cleanup left the export: %v", name, err)
		}
	}
	if err = os.MkdirAll(filepath.Join(cleanup, "batches", "1"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cleanup, "batches", "1", "reply.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = cleanupCompletedAgentExports(f.l); err == nil {
		t.Fatal("cleanup removed files without a descriptor")
	}
}

func TestCorrectedCheck_TwoCorrectionsOfOneEdition(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, true)
	second := f.export(t)
	replies := [][]byte{f.reply(t, second, second, "correction", 1, f.edits(t, second, 1, "7", "8")), f.reply(t, second, second, "correction", 2, "")}
	f.write(t, second, replies, []correctionReceipt{{"second-model", f.at.Add(time.Minute)}, {"second-model", f.at.Add(time.Minute)}})
	if _, err := f.importAt(second, f.at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	if len(records) != 2 {
		t.Fatalf("expected two corrections, got %d", len(records))
	}
	recordB, manifestB, _ := f.correctionReading(t, records[1])
	run := f.exportCheck(t)
	f.writeCheck(t, run, "sol-model", [][]byte{f.envelope(t, run, run, "corrected_check", 1, cleanCheckResult(8)), f.envelope(t, run, run, "corrected_check", 2, cleanCheckResult(2))}, f.at.Add(2*time.Hour))
	if _, err := f.importCheck(run, f.at.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	checks := f.checkRecords()
	if len(checks) != 1 || checks[0].Sequence <= recordB.Sequence {
		t.Fatalf("unexpected check records %+v", checks)
	}
	checkA := checks[0]
	if _, err := f.proveCheck(checkA); err != nil {
		t.Fatalf("check bound to A: %v", err)
	}
	checkers, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	inA, err := correctedCheckInputFor(f.l, f.visionKey, f.vision, f.manifest, checkA.Sequence, checkers, terms)
	if err != nil {
		t.Fatal(err)
	}
	inB, err := correctedCheckInputFor(f.l, f.visionKey, f.vision, manifestB, checkA.Sequence, checkers, terms)
	if err != nil {
		t.Fatal(err)
	}
	if inA.check.reading.input == inB.check.reading.input || inA.check.reading.pages[9].Text == inB.check.reading.pages[9].Text || inB.correctionAt.After(f.at.Add(2*time.Hour)) {
		t.Fatal("corrections A and B do not differ within one receipt window")
	}
	path, err := agentBundlePath(f.l, checkA)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := readBundleDirectory(path, "check")
	if err != nil {
		t.Fatal(err)
	}
	members, err := readAgentCheckMembers(nil, path, bundle.Check)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = verifyCorrectedCheckBundle(f.l.id, checkA, inA, bundle, members); err != nil {
		t.Fatalf("check bound to A: %v", err)
	}
	if _, err = verifyCorrectedCheckBundle(f.l.id, checkA, inB, bundle, members); err == nil {
		t.Fatal("accepted a check of A paired with B")
	}
	forged := checkA
	forged.CorrectedManifestSHA256 = manifestB
	if _, err = f.proveCheck(forged); err == nil {
		t.Fatal("proof accepted a check of A recorded as B")
	}
	visionDigest := hashLine(f.vision.Manifest)
	bundleA := filepath.Join(f.work, "ocr", "agent-bundles", "correction", f.correction.CorrectionKey, f.correction.AgentRunID)
	manifestA, err := os.ReadFile(filepath.Join(bundleA, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(bundleA, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	found, err := correctionForManifest(f.l, visionDigest, manifestB, uint64(len(f.l.records)))
	if err != nil || found != recordB {
		t.Fatalf("lookup stopped at a missing manifest: %+v %v", found, err)
	}
	if _, err = correctedCheckInputFor(f.l, f.visionKey, f.vision, manifestB, uint64(len(f.l.records)), checkers, terms); err != nil {
		t.Fatalf("full proof of B: %v", err)
	}
	if err = os.WriteFile(filepath.Join(bundleA, "manifest.json"), manifestA, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(bundleA, 0755); err != nil {
		t.Fatal(err)
	}
	if found, err = correctionForManifest(f.l, visionDigest, manifestB, uint64(len(f.l.records))); err != nil || found != recordB {
		t.Fatalf("lookup stopped at an unsafe candidate: %+v %v", found, err)
	}
	if _, err = correctionForManifest(f.l, visionDigest, f.manifest, uint64(len(f.l.records))); err == nil {
		t.Fatal("lookup matched an unsafe candidate")
	}
	if err = os.Chmod(bundleA, 0700); err != nil {
		t.Fatal(err)
	}
}
