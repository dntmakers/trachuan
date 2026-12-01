package ocr

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type sealedCorrection struct {
	*correctedFixture
	reg    *registry.Registry
	out    string
	refs   map[string]fileReference
	row    captureRow
	vision string
}

func (f *correctedFixture) sealCorrection(t *testing.T, waivers []byte) *sealedCorrection {
	t.Helper()
	reg := f.captureRegistry()
	var parsed *waiverFile
	if waivers != nil {
		var err error
		if parsed, err = parseWaivers(waivers, reg); err != nil {
			t.Fatal(err)
		}
	}
	rows := f.captureRows(t, reg, 2, parsed)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err = os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	refs, err := sealCapturedRows(f.l, rows, reg, f.work, out, waivers, 2)
	if err != nil {
		t.Fatal(err)
	}
	return &sealedCorrection{correctedFixture: f, reg: reg, out: out, refs: refs, row: rows[0], vision: *rows[0].Vision.ManifestSHA256}
}

func (s *sealedCorrection) bound() map[string]string {
	bound := make(map[string]string, len(s.refs))
	for path, ref := range s.refs {
		bound[path] = ref.SHA256
	}
	return bound
}

func TestCaptureCorrection_SealsSnapshotFour(t *testing.T) {
	f := newCorrectedFixture(t, false)
	checkRecord := f.checkedCorrection(t)
	s := f.sealCorrection(t, nil)
	c := s.row.correction.choice
	selection, err := os.ReadFile(filepath.Join(s.out, "ocr", "selection.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := `"correction":{"manifest_sha256":"` + f.manifest + `","source_check_manifest_sha256":"` + f.source + `","check_manifest_sha256":"` + c.checkManifestSHA256 + `"}}` + "\n"
	if !strings.HasPrefix(string(selection), `{"schema_version":2,`) || !strings.HasSuffix(string(selection), want) {
		t.Fatalf("selection: %s", selection)
	}
	for _, path := range []string{"ocr/corrected/" + f.manifest + "/manifest.json", "ocr/corrected/" + f.manifest + "/edits.jsonl", "ocr/corrected/" + f.manifest + "/replies/1.json", "ocr/check/" + f.source + "/check.json", "ocr/check/" + c.checkManifestSHA256 + "/replies/1.json", "ocr/vision/" + s.vision + "/images/1.jpg", "ocr/ledger.jsonl"} {
		if _, ok := s.refs[path]; !ok {
			t.Errorf("missing sealed %s", path)
		}
	}
	ledger, err := os.ReadFile(filepath.Join(s.out, "ocr", "ledger.jsonl"))
	if err != nil || bytes.Count(ledger, []byte{'\n'}) != int(checkRecord.Sequence)+1 {
		t.Fatalf("ledger prefix lines %d: %v", bytes.Count(ledger, []byte{'\n'}), err)
	}
	decisions, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	decision := decisions[EditionKey{Code: f.code, Version: f.version}]
	if !decision.Admitted || !decision.Corrected || !slices.Equal(decision.Pages, []string{"Article 8 section x"}) {
		t.Fatalf("decision: %+v", decision)
	}
	if _, err = verifyReplayVersion(s.out, s.reg, s.bound(), 1); err == nil {
		t.Fatal("selection 1 reader accepted schema 2 rows")
	}
}

func TestCaptureCorrection_Waivers(t *testing.T) {
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	sourceWaiver := correctionWaiver(waiverBinding{Code: f.code, Version: f.version, PDFSHA256: f.vision.Vision.PDFSHA256, CheckManifestSHA256: f.source}, correctionWaiverItem(waiverDigest, "8", " "))
	s := f.sealCorrection(t, sourceWaiver)
	if s.row.correction == nil {
		t.Fatal("malformed waiver for the skipped Vision check blocked the correction")
	}
	if _, err := ocrGateVersion(s.out, s.reg, s.bound(), sourceWaiver, 2); err != nil {
		t.Fatalf("replay read the skipped Vision waiver: %v", err)
	}
	checkWaiver := correctionWaiver(waiverBinding{Code: f.code, Version: f.version, PDFSHA256: f.vision.Vision.PDFSHA256, CheckManifestSHA256: s.row.correction.choice.checkManifestSHA256}, correctionWaiverItem(waiverDigest, "8", " "))
	parsed, err := parseWaivers(checkWaiver, s.reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = captureSelectionWith(t.Context(), nil, f.l, true, s.reg, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, selectionPolicy{version: 2, waivers: parsed}); err == nil || !strings.Contains(err.Error(), "validate OCR waiver") {
		t.Fatalf("malformed exact waiver of the chosen correction: %v", err)
	}
	if _, err = ocrGateVersion(s.out, s.reg, s.bound(), checkWaiver, 2); err == nil {
		t.Fatal("replay accepted a malformed exact waiver of the chosen correction")
	}
}
