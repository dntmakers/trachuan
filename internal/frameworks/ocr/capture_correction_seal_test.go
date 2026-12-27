package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	s, err := f.sealWith(t, f.captureRegistry(), waivers, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *correctedFixture) sealWith(t *testing.T, reg *registry.Registry, waivers []byte, edit func([]captureRow)) (*sealedCorrection, error) {
	t.Helper()
	var parsed *waiverFile
	if waivers != nil {
		var err error
		if parsed, err = parseWaivers(waivers, reg); err != nil {
			t.Fatal(err)
		}
	}
	rows := f.captureRows(t, reg, 2, parsed)
	if edit != nil {
		edit(rows)
	}
	out := privateOutput(t)
	refs, err := sealCapturedRows(f.l, rows, reg, f.work, out, selectionPolicy{version: 2, waivers: parsed})
	s := &sealedCorrection{correctedFixture: f, reg: reg, out: out, refs: refs, row: rows[0]}
	if rows[0].Vision.ManifestSHA256 != nil {
		s.vision = *rows[0].Vision.ManifestSHA256
	}
	return s, err
}

func privateOutput(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	if err = os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	return out
}

func (s *sealedCorrection) bound() map[string]string {
	bound := make(map[string]string, len(s.refs))
	for path, ref := range s.refs {
		bound[path] = ref.SHA256
	}
	return bound
}

func TestCaptureCorrection_SealsSnapshotFour(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

func (f *correctedFixture) claudeVisionCheck(t *testing.T, at time.Time) string {
	t.Helper()
	terms := registry.OCRTerms{Provider: "claude", AccountProfile: "claude-commercial-standard", Operations: []registry.OCROperation{{Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages"}, {Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages/count_tokens"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://www.anthropic.com"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	f.reg.OCRProviderTerms["synthetic-terms"] = terms
	raw, err := json.Marshal(terms)
	if err != nil {
		t.Fatal(err)
	}
	_, recipe, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(f.vision.Manifest), Recipe: recipe, Terms: hashLine(raw)}
	digest, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	v := f.vision.Vision
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	pages := make([]Page, len(f.vision.Pages))
	for i, page := range f.vision.Pages {
		pages[i] = Page{Image: f.jpegs[i], Text: page.Text}
	}
	count, err := makeCountReceipt(f.l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(f.l, "claude", cap, "synthetic-terms", key.Terms, at, 4_640_000, pageIdentity{CheckKey: digest, InputDigest: hashReceipt(count)})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), f.l, cap, id), "checker", "synthetic-terms", key.Terms, at); err != nil {
		t.Fatal(err)
	}
	result, err := validateCheckResponse(testMessage(t, cleanCheckResult(len(pages))), pages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saveCheckEvidence(f.l, id, key, count, pages, ClaudeUsage{Input: 123, Output: 45, Final: true}, &result, "", at); err != nil {
		t.Fatal(err)
	}
	if err = f.l.complete(id, 123, 45, at); err != nil {
		t.Fatal(err)
	}
	files, err := buildCheckFiles(f.l, f.vision, cap, key, id)
	if err != nil {
		t.Fatal(err)
	}
	m, err := decodeCheckManifest(files["manifest.json"])
	if err != nil {
		t.Fatal(err)
	}
	m.TermsID = "synthetic-terms"
	if files["manifest.json"], _, err = encodeCheckManifest(m); err != nil {
		t.Fatal(err)
	}
	seq, err := f.l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = publishCheckFiles(f.l, seq, f.visionKey, digest, files, f.reg.OCRProviderTerms, false); err != nil {
		t.Fatal(err)
	}
	return hashLine(files["manifest.json"])
}

func TestCaptureCorrection_ReplayGateRefusesDifferentDecision(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	_, err := f.sealWith(t, f.captureRegistry(), nil, func(rows []captureRow) {
		rows[0].correction.choice.decision.Pages = []string{"Article 7 section x"}
	})
	if err == nil || !strings.Contains(err.Error(), "differs from capture") {
		t.Fatalf("published a selection the replay gate decides differently: %v", err)
	}
}

func TestCaptureCorrection_SealsIndependentVisionCheck(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	checkRecord := f.checkedCorrection(t)
	api := f.claudeVisionCheck(t, f.at.Add(3*time.Minute))
	run := f.visionRun(t, "vision-model", f.at.Add(4*time.Minute))
	if _, err := f.importCheck(run, f.at.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.reg.Frameworks[0].OCR.Checkers = append([]registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: "synthetic-terms"}}, f.reg.Frameworks[0].OCR.Checkers...)
	s := f.sealCorrection(t, nil)
	if *s.row.Checker.ManifestSHA256 != api || s.row.correction == nil || s.row.correction.choice.sourceCheckManifestSHA256 != f.source || api == f.source {
		t.Fatalf("row: %+v", s.row)
	}
	for _, path := range []string{"ocr/check/" + api + "/check.json", "ocr/check/" + f.source + "/replies/1.json", "ocr/check/" + s.row.correction.choice.checkManifestSHA256 + "/replies/1.json"} {
		if _, ok := s.refs[path]; !ok {
			t.Errorf("missing sealed %s", path)
		}
	}
	data, err := os.ReadFile(filepath.Join(s.out, "ocr", "check", api, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := decodeCheckManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := os.ReadFile(filepath.Join(s.out, "ocr", "ledger.jsonl"))
	lines := int64(bytes.Count(ledger, []byte{'\n'}))
	if err != nil || m.Ledger.Sequence <= int64(checkRecord.Sequence) || lines != m.Ledger.Sequence+1 || lines >= int64(len(f.l.records)) {
		t.Fatalf("ledger prefix %d, Vision check %d, corrected check %d, live %d: %v", lines, m.Ledger.Sequence, checkRecord.Sequence, len(f.l.records), err)
	}
	if _, err = ocrGateVersion(s.out, s.reg, s.bound(), nil, 2); err != nil {
		t.Fatal(err)
	}
	t.Run("source check", func(t *testing.T) {
		out := copySealedOutput(t, s.out)
		selection := filepath.Join(out, "ocr", "selection.jsonl")
		raw, err := os.ReadFile(selection)
		if err != nil {
			t.Fatal(err)
		}
		changed := bytes.Replace(raw, []byte(`"source_check_manifest_sha256":"`+f.source), []byte(`"source_check_manifest_sha256":"`+api), 1)
		if bytes.Equal(raw, changed) {
			t.Fatal("no source digest")
		}
		if err = os.WriteFile(selection, changed, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = ocrGateVersion(out, s.reg, testSealedBindings(t, out), nil, 2); err == nil || !strings.Contains(err.Error(), "selection source check mismatch") {
			t.Fatalf("accepted another verified Vision check as source: %v", err)
		}
	})
}
