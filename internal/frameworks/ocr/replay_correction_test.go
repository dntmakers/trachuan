package ocr

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplayCorrection_RefusesTamperedDependencies(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	s := f.sealCorrection(t, nil)
	c := s.row.correction.choice
	moved := f.work + "-moved"
	if err := os.Rename(f.work, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2); err != nil {
		t.Fatalf("replay used the live store: %v", err)
	}
	if err := os.Rename(moved, f.work); err != nil {
		t.Fatal(err)
	}
	flip := func(data []byte) []byte {
		out := bytes.Clone(data)
		out[len(out)/2] ^= 1
		return out
	}
	corrected, check, source, vision := "ocr/corrected/"+c.manifestSHA256+"/", "ocr/check/"+c.checkManifestSHA256+"/", "ocr/check/"+c.sourceCheckManifestSHA256+"/", "ocr/vision/"+s.vision+"/"
	for _, tc := range []struct {
		name, path string
		change     func([]byte) []byte
		rebind     bool
	}{
		{"unbound edits", corrected + "edits.jsonl", flip, false},
		{"edits", corrected + "edits.jsonl", flip, true},
		{"correction reply", corrected + "replies/1.json", flip, true},
		{"correction batches", corrected + "batches.json", flip, true},
		{"correction evidence", corrected + "correction.json", flip, true},
		{"correction pages digest", corrected + "manifest.json", func(b []byte) []byte {
			out := bytes.Clone(b)
			at := bytes.Index(out, []byte(`"pages_sha256":"`)) + len(`"pages_sha256":"`)
			copy(out[at:at+64], strings.Repeat("0", 64))
			return out
		}, true},
		{"corrected check reply", check + "replies/1.json", flip, true},
		{"corrected check evidence", check + "check.json", flip, true},
		{"source check reply", source + "replies/1.json", flip, true},
		{"Vision page text", vision + "pages.jsonl", func(b []byte) []byte { return bytes.Replace(b, []byte("Article 7"), []byte("Article 9"), 1) }, true},
		{"Vision image", vision + "images/1.jpg", flip, true},
		{"ledger prefix", "ocr/ledger.jsonl", func(b []byte) []byte { return b[:bytes.LastIndexByte(b[:len(b)-1], '\n')+1] }, true},
		{"selection check digest", "ocr/selection.jsonl", func(b []byte) []byte {
			return bytes.Replace(b, []byte(`"check_manifest_sha256":"`+c.checkManifestSHA256), []byte(`"check_manifest_sha256":"`+strings.Repeat("1", 64)), 1)
		}, true},
		{"selection source digest", "ocr/selection.jsonl", func(b []byte) []byte {
			return bytes.Replace(b, []byte(`"source_check_manifest_sha256":"`+c.sourceCheckManifestSHA256), []byte(`"source_check_manifest_sha256":"`+c.checkManifestSHA256), 1)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(s.out, filepath.FromSlash(tc.path))
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			changed := tc.change(original)
			if bytes.Equal(changed, original) {
				t.Fatal("tamper made no change")
			}
			if err = os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if e := os.WriteFile(path, original, 0600); e != nil {
					t.Error(e)
				}
			}()
			bound := s.bound()
			if tc.rebind {
				bound[tc.path] = hashLine(changed)
			}
			_, err = ocrGateVersion(s.out, s.reg, bound, nil, 2)
			if err == nil || !strings.Contains(err.Error(), "OCR snapshot integrity") {
				t.Fatalf("accepted tampered %s: %v", tc.path, err)
			}
		})
	}
	if _, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2); err != nil {
		t.Fatalf("restored snapshot: %v", err)
	}
}

func TestReplayCorrection_VersionPairs(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	s := f.sealCorrection(t, nil)
	path := filepath.Join(s.out, "ocr", "selection.jsonl")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := decodeSelection(original, 2)
	if err != nil {
		t.Fatal(err)
	}
	rows[0].SchemaVersion, rows[0].Correction = 1, nil
	legacy, err := encodeSelection(rows, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	bound := s.bound()
	bound["ocr/selection.jsonl"] = hashLine(legacy)
	if _, err = ocrGateVersion(s.out, s.reg, bound, nil, 2); err == nil {
		t.Fatal("selection 2 reader accepted schema 1 rows")
	}
	decisions, err := ocrGateVersion(s.out, s.reg, bound, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if d := decisions[EditionKey{Code: f.code, Version: f.version}]; d.Corrected || !d.Admitted || d.Pages[0] != "Article 7 section x" {
		t.Fatalf("legacy decision: %+v", d)
	}
	if err = os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	optOut := f.captureRegistry()
	ocr := *optOut.Frameworks[0].OCR
	ocr.SchemaVersion, ocr.Correction = 2, nil
	optOut.Frameworks[0].OCR = &ocr
	if _, err = ocrGateVersion(s.out, optOut, s.bound(), nil, 2); err == nil {
		t.Fatal("replay accepted a correction for an edition without opt-in")
	}
}

func forgeSealedBundle(t *testing.T, s *sealedCorrection, kind, digest, member string, data []byte, manifest func([]byte, fileReference) []byte) map[string]string {
	t.Helper()
	oldDir := filepath.Join(s.out, "ocr", kind, digest)
	files := readTree(t, oldDir)
	files[member] = data
	files["manifest.json"] = manifest(files["manifest.json"], fileReference{SHA256: hashLine(data), Size: int64(len(data))})
	forged := hashLine(files["manifest.json"])
	newDir := filepath.Join(s.out, "ocr", kind, forged)
	bound := s.bound()
	for name, content := range files {
		path := filepath.Join(newDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
		bound["ocr/"+kind+"/"+forged+"/"+name] = hashLine(content)
	}
	t.Cleanup(func() { _ = os.RemoveAll(newDir) })
	selectionPath := filepath.Join(s.out, "ocr", "selection.jsonl")
	selection, err := os.ReadFile(selectionPath)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(selection, []byte(digest), []byte(forged), 1)
	if err = os.WriteFile(selectionPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.WriteFile(selectionPath, selection, 0600) })
	bound["ocr/selection.jsonl"] = hashLine(changed)
	return bound
}

func TestReplayCorrection_RefusesConsistentForgery(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	s := f.sealCorrection(t, nil)
	c := s.row.correction.choice
	t.Run("edits", func(t *testing.T) {
		edits := []byte(`{"page":1,"finding_sha256":"` + strings.Repeat("a", 64) + `","start":8,"end":9,"replacement":"9"}` + "\n")
		bound := forgeSealedBundle(t, s, "corrected", c.manifestSHA256, "edits.jsonl", edits, func(raw []byte, ref fileReference) []byte {
			m, err := decodeCorrectionManifest(raw)
			if err != nil {
				t.Fatal(err)
			}
			m.Edits = ref
			out, _, err := encodeCorrectionManifest(m)
			if err != nil {
				t.Fatal(err)
			}
			return out
		})
		if _, err := ocrGateVersion(s.out, s.reg, bound, nil, 2); err == nil || !strings.Contains(err.Error(), "correction evidence mismatch") {
			t.Fatalf("accepted forged edits: %v", err)
		}
	})
	t.Run("corrected check reply", func(t *testing.T) {
		reply := []byte(`{"forged":true}`)
		bound := forgeSealedBundle(t, s, "check", c.checkManifestSHA256, "replies/1.json", reply, func(raw []byte, ref fileReference) []byte {
			m, err := decodeCheckManifest(raw)
			if err != nil {
				t.Fatal(err)
			}
			m.Replies = []fileReference{ref}
			out, _, err := encodeCheckManifest(m)
			if err != nil {
				t.Fatal(err)
			}
			return out
		})
		if _, err := ocrGateVersion(s.out, s.reg, bound, nil, 2); err == nil || !strings.Contains(err.Error(), "OCR snapshot integrity") || strings.Contains(err.Error(), "unbound") {
			t.Fatalf("accepted forged corrected check: %v", err)
		}
	})
}
