package ocr

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type forgedCorrection struct {
	manifest correctionManifest
	evidence correctionEvidence
	files    map[string][]byte
}

func copySealedOutput(t *testing.T, from string) string {
	t.Helper()
	out := privateOutput(t)
	for name, data := range readTree(t, from) {
		path := filepath.Join(out, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func writeForgedBundle(t *testing.T, out, kind, old string, files map[string][]byte) {
	t.Helper()
	digest := hashLine(files["manifest.json"])
	for name, data := range files {
		path := filepath.Join(out, "ocr", kind, digest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	selection := filepath.Join(out, "ocr", "selection.jsonl")
	data, err := os.ReadFile(selection)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(selection, bytes.Replace(data, []byte(old), []byte(digest), 1), 0600); err != nil {
		t.Fatal(err)
	}
}

func rewriteSealedLedger(t *testing.T, out string, sequence int64, change func(*ledgerRecord)) string {
	t.Helper()
	path := filepath.Join(out, "ocr", "ledger.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'})
	var rewritten []byte
	head, target := "", ""
	for i, line := range lines {
		var record ledgerRecord
		if err = json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		if int64(i) == sequence {
			change(&record)
		}
		if int64(i) > sequence {
			record.Previous = head
		}
		encoded, e := json.Marshal(record)
		if e != nil {
			t.Fatal(e)
		}
		head = hashLine(encoded)
		if int64(i) == sequence {
			target = head
		}
		rewritten = append(append(rewritten, encoded...), '\n')
	}
	if err = os.WriteFile(path, rewritten, 0600); err != nil {
		t.Fatal(err)
	}
	return target
}

func (s *sealedCorrection) forgeCorrection(t *testing.T, change func(*forgedCorrection)) (string, map[string]string) {
	t.Helper()
	out := copySealedOutput(t, s.out)
	old := s.row.correction.choice.manifestSHA256
	files := readTree(t, filepath.Join(out, "ocr", "corrected", old))
	f := forgedCorrection{files: files}
	var err error
	if f.manifest, err = decodeCorrectionManifest(files["manifest.json"]); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(files["correction.json"], &f.evidence); err != nil {
		t.Fatal(err)
	}
	change(&f)
	ref := func(data []byte) fileReference { return fileReference{SHA256: hashLine(data), Size: int64(len(data))} }
	for i := range f.manifest.Replies {
		reply := files["replies/"+strconv.Itoa(i+1)+".json"]
		f.manifest.Replies[i], f.evidence.Replies[i] = ref(reply), ref(reply)
		f.evidence.Receipts[i].SHA256, f.evidence.Receipts[i].Size = ref(reply).SHA256, ref(reply).Size
	}
	if files["correction.json"], err = json.Marshal(f.evidence); err != nil {
		t.Fatal(err)
	}
	f.manifest.Evidence, f.manifest.Batches, f.manifest.Edits = ref(files["correction.json"]), ref(files["batches.json"]), ref(files["edits.jsonl"])
	f.manifest.Ledger.SHA256 = rewriteSealedLedger(t, out, f.manifest.Ledger.Sequence, func(r *ledgerRecord) { r.Evidence = f.manifest.Evidence.SHA256 })
	if files["manifest.json"], _, err = encodeCorrectionManifest(f.manifest); err != nil {
		t.Fatal(err)
	}
	writeForgedBundle(t, out, "corrected", old, files)
	return out, testSealedBindings(t, out)
}

func (s *sealedCorrection) forgeCorrectedCheck(t *testing.T, change func(map[string][]byte)) (string, map[string]string) {
	t.Helper()
	out := copySealedOutput(t, s.out)
	old := s.row.correction.choice.checkManifestSHA256
	files := readTree(t, filepath.Join(out, "ocr", "check", old))
	change(files)
	m, err := decodeCheckManifest(files["manifest.json"])
	if err != nil {
		t.Fatal(err)
	}
	batches := fileReference{SHA256: hashLine(files["batches.json"]), Size: int64(len(files["batches.json"]))}
	m.Batches = &batches
	if files["manifest.json"], _, err = encodeCheckManifest(m); err != nil {
		t.Fatal(err)
	}
	writeForgedBundle(t, out, "check", old, files)
	return out, testSealedBindings(t, out)
}

func TestReplayCorrection_IsolatedGuards(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	s := f.sealCorrection(t, nil)
	if _, err := ocrGateVersion(copySealedOutput(t, s.out), s.reg, s.bound(), nil, 2); err != nil {
		t.Fatalf("copied snapshot: %v", err)
	}
	if out, bound := s.forgeCorrection(t, func(*forgedCorrection) {}); out == s.out {
		t.Fatal("forgery reused the sealed output")
	} else if _, err := ocrGateVersion(out, s.reg, bound, nil, 2); err != nil {
		t.Fatalf("an unchanged rebinding must replay: %v", err)
	}
	replyEdit := func(old, replacement string) func(*forgedCorrection) {
		return func(c *forgedCorrection) {
			reply := c.files["replies/1.json"]
			changed := bytes.Replace(reply, []byte(old), []byte(replacement), 1)
			if bytes.Equal(reply, changed) {
				t.Fatalf("reply has no %s", old)
			}
			c.files["replies/1.json"] = changed
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*forgedCorrection)
		want   string
	}{
		{"page digest", func(c *forgedCorrection) { c.manifest.PagesSHA256 = strings.Repeat("0", 64) }, "correction evidence mismatch"},
		{"edit proof", replyEdit(`"after":"8"`, `"after":"9"`), "batch 1: invalid correction edits"},
		{"reply binding", replyEdit(`"run_id":"`, `"run_id":"0`), "invalid correction reply"},
		{"receipt time", func(c *forgedCorrection) {
			c.evidence.Receipts[0].DispatchedAt = f.sourceAt.Add(-time.Minute).Format(time.RFC3339Nano)
		}, "invalid agent receipts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, bound := s.forgeCorrection(t, tc.change)
			_, err := ocrGateVersion(out, s.reg, bound, nil, 2)
			if err == nil || !strings.Contains(err.Error(), "OCR snapshot integrity") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q: %v", tc.want, err)
			}
		})
	}
	t.Run("full-page check", func(t *testing.T) {
		out, bound := s.forgeCorrectedCheck(t, func(files map[string][]byte) {
			batches := bytes.Clone(files["batches.json"])
			at := bytes.Index(batches, []byte(`"input_sha256":"`)) + len(`"input_sha256":"`)
			if bytes.Equal(batches[at:at+64], []byte(f.vision.InputSHA256)) {
				t.Fatal("corrected input equals Vision input")
			}
			copy(batches[at:at+64], f.vision.InputSHA256)
			files["batches.json"] = batches
		})
		if _, err := ocrGateVersion(out, s.reg, bound, nil, 2); err == nil || !strings.Contains(err.Error(), "agent batches mismatch") {
			t.Fatalf("accepted a check over other pages: %v", err)
		}
	})
}
