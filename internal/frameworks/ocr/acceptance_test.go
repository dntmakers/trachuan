package ocr

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCISBenchmark_AcceptEditionBinding(t *testing.T) {
	f := registry.Framework{Code: "cisbenchocifoundations", Version: "v3.1.2", OCR: &registry.OCR{Source: "invented.pdf"}, Files: []registry.File{{Path: "invented.pdf", SHA256: strings.Repeat("a", 64), Size: 1, Role: "text", Format: "pdf"}}}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{f}}
	if _, _, err := acceptanceEdition(reg, f.Code, f.Version); err == nil {
		t.Error("acceptance selector admitted a mismatched benchmark source")
	}
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "trachuan"), 0700); err != nil {
		t.Fatal(err)
	}
	called := false
	options := AgentExportOptions{ReadPDF: func(registry.File) ([]byte, error) { called = true; return nil, nil }}
	_, err := AcceptEdition(context.Background(), source, t.TempDir(), reg, f.Code, f.Version, options)
	if err == nil || !strings.Contains(err.Error(), "benchmark parser binding") || called {
		t.Errorf("AcceptEdition did not reject at binding selection: %v", err)
	}
	f.Parser = "cisbenchocifoundations-v3-1-2-pdf"
	f.Access, f.Ordinal, f.CitationScheme = "licensed", 1, "cis-benchmark"
	f.ParseSource = f.OCR.Source
	f.Files[0].SHA256 = parse.Default()[f.Parser].SourceSHA
	reg.Frameworks[0] = f
	_, err = AcceptEdition(context.Background(), source, t.TempDir(), reg, f.Code, f.Version, options)
	if err == nil || !strings.Contains(err.Error(), "does not support OCR pages") || called {
		t.Errorf("AcceptEdition accepted a non-OCR benchmark binding: %v", err)
	}
}

func (f *correctionFixture) acceptanceRegistry() *registry.Registry {
	reg := *f.reg
	other := f.reg.Frameworks[0]
	other.Code = "other"
	reg.Frameworks = append(slices.Clone(f.reg.Frameworks), other)
	return &reg
}

func acceptanceWaivers(entries ...[]byte) []byte {
	out := []byte("schema_version: 1\nwaivers:\n")
	for _, entry := range entries {
		out = append(out, bytes.TrimPrefix(entry, []byte("schema_version: 1\nwaivers:\n"))...)
	}
	return out
}

func (f *correctedFixture) parseStream(t *testing.T, s *sealedCorrection) []byte {
	t.Helper()
	decisions, err := ocrGateVersion(s.out, s.reg, s.bound(), nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	decision := decisions[EditionKey{Code: f.code, Version: f.version}]
	if !decision.Admitted {
		t.Fatalf("parse gate blocked: %+v", decision)
	}
	rows := make([]bundlePage, len(decision.Pages))
	for i, text := range decision.Pages {
		rows[i] = bundlePage{Page: i + 1, Text: text, ImageSHA256: f.vision.Vision.Images[i].SHA256}
	}
	stream, _, err := encodeBundlePages(rows)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

func (f *correctionFixture) acceptor(t *testing.T) func(*registry.Registry, []byte, string) (string, error) {
	t.Helper()
	managed, clock := f.closedLedger(t)
	return func(reg *registry.Registry, waivers []byte, code string) (string, error) {
		return acceptEdition(context.Background(), managed, f.work, reg, waivers, code, f.version, f.opts, clock)
	}
}

func (f *correctionFixture) closedLedger(t *testing.T) (string, func() time.Time) {
	t.Helper()
	managed := f.l.lock.path
	last, err := utcTime(f.l.records[len(f.l.records)-1].At)
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return last.Add(time.Hour) }
	if err = f.l.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		l, e := openLedgerAt(managed, f.work, clock())
		if e != nil {
			t.Errorf("reopen after acceptance: %v", e)
			return
		}
		_ = l.Close()
	})
	return managed, clock
}

func (f *correctionFixture) accept(t *testing.T, reg *registry.Registry, waivers []byte) (string, error) {
	t.Helper()
	return f.acceptor(t)(reg, waivers, f.code)
}

func acceptanceTree(t *testing.T, work, run string) map[string][]byte {
	t.Helper()
	dir := filepath.Join(work, "ocr", "acceptance", run)
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 || !validHex(run, 32) {
		t.Fatalf("acceptance directory %q: %v %v", run, info, err)
	}
	files := readTree(t, dir)
	for name := range files {
		member, e := os.Stat(filepath.Join(dir, name))
		if e != nil || member.Mode().Perm() != 0600 {
			t.Fatalf("member %s: %v %v", name, member, e)
		}
	}
	return files
}

func acceptanceJSON(code, version, pdf, reading, check, verdict string, admitted bool, pages string) string {
	value := func(s string) string {
		if s == "" {
			return "null"
		}
		return `"` + s + `"`
	}
	state := "false"
	if admitted {
		state = "true"
	}
	return `{"schema_version":1,"code":"` + code + `","version":"` + version + `","pdf_sha256":"` + pdf + `","reading_manifest_sha256":` + value(reading) + `,"check_manifest_sha256":` + value(check) + `,"verdict":` + value(verdict) + `,"admitted":` + state + `,"pages_sha256":` + value(pages) + `}`
}

func TestAcceptance_ParserLessCorrectedReading(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	s := f.sealCorrection(t, nil)
	want := f.parseStream(t, s)
	choice := s.row.correction.choice
	reg := f.acceptanceRegistry()
	if reg.Frameworks[0].Parser != "" || reg.Frameworks[0].Files[0].Role != "guide" {
		t.Fatal("fixture edition is not a parser-less guide edition")
	}
	pdf := f.vision.Vision.PDFSHA256
	skipped := correctionWaiver(waiverBinding{Code: f.code, Version: f.version, PDFSHA256: pdf, CheckManifestSHA256: f.source}, correctionWaiverItem(waiverDigest, "8", " "))
	other := correctionWaiver(waiverBinding{Code: "other", Version: f.version, PDFSHA256: pdf, CheckManifestSHA256: strings.Repeat("e", 64)}, correctionWaiverItem(strings.Repeat("f", 64), " ", " "))
	path, err := agentBundlePath(f.l, f.correction)
	if err != nil {
		t.Fatal(err)
	}
	corrected, err := readCorrectedBundleDirectory(path, nil)
	if err != nil || corrected.manifest.PagesSHA256 != hashLine(want) {
		t.Fatalf("corrected page stream digest differs from parse: %v", err)
	}
	run, err := f.accept(t, reg, acceptanceWaivers(skipped, other))
	if err != nil {
		t.Fatal(err)
	}
	files := acceptanceTree(t, f.work, run)
	if len(files) != 2 || !bytes.Equal(files["resolved-pages.jsonl"], want) {
		t.Fatalf("resolved reading differs from parse: %q want %q", files["resolved-pages.jsonl"], want)
	}
	expected := acceptanceJSON(f.code, f.version, pdf, f.manifest, choice.checkManifestSHA256, "clean", true, hashLine(want))
	if string(files["decision.json"]) != expected {
		t.Fatalf("decision %s\nwant %s", files["decision.json"], expected)
	}
}

func TestAcceptance_ParserLessVisionReading(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	s := f.sealCorrection(t, nil)
	want := f.parseStream(t, s)
	vision, err := os.ReadFile(filepath.Join(f.work, "ocr", "vision", f.visionKey, "pages.jsonl"))
	if err != nil || !bytes.Equal(vision, want) {
		t.Fatalf("parse stream differs from Vision: %v", err)
	}
	run, err := f.accept(t, f.acceptanceRegistry(), nil)
	if err != nil {
		t.Fatal(err)
	}
	files := acceptanceTree(t, f.work, run)
	if len(files) != 2 || !bytes.Equal(files["resolved-pages.jsonl"], want) {
		t.Fatalf("resolved reading differs from parse: %q", files["resolved-pages.jsonl"])
	}
	expected := acceptanceJSON(f.code, f.version, f.vision.Vision.PDFSHA256, hashLine(f.vision.Manifest), f.source, "flagged", true, f.vision.Vision.Pages.SHA256)
	if string(files["decision.json"]) != expected {
		t.Fatalf("decision %s\nwant %s", files["decision.json"], expected)
	}
}

func TestAcceptance_BlockedPublishesOnlyDecision(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	evidence := filepath.Join(f.work, "ocr", "agent-results", strings.Repeat("5", 32), "check.json")
	original, err := os.ReadFile(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(evidence, append(original, 'x'), 0600); err != nil {
		t.Fatal(err)
	}
	run, err := f.accept(t, f.acceptanceRegistry(), nil)
	if err != nil {
		t.Fatal(err)
	}
	files := acceptanceTree(t, f.work, run)
	expected := acceptanceJSON(f.code, f.version, f.vision.Vision.PDFSHA256, hashLine(f.vision.Manifest), "", "", false, "")
	if len(files) != 1 || string(files["decision.json"]) != expected {
		t.Fatalf("blocked acceptance files %v decision %s\nwant %s", slices.Collect(maps.Keys(files)), files["decision.json"], expected)
	}
}

func TestAcceptance_WaiverFileShape(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		waivers func(f *correctedFixture) []byte
	}{
		{"malformed shape", func(*correctedFixture) []byte { return []byte("schema_version: 1\nwaivers: []\nextra: 1\n") }},
		{"unregistered edition", func(f *correctedFixture) []byte {
			return correctionWaiver(waiverBinding{Code: "missing", Version: f.version, PDFSHA256: strings.Repeat("a", 64), CheckManifestSHA256: strings.Repeat("b", 64)})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCorrectedFixture(t, false)
			_, err := f.accept(t, f.acceptanceRegistry(), tc.waivers(f))
			if err == nil || !strings.Contains(err.Error(), "parse OCR waivers") {
				t.Fatalf("acceptance error %v", err)
			}
			if _, statErr := os.Lstat(filepath.Join(f.work, "ocr", "acceptance")); !os.IsNotExist(statErr) {
				t.Fatalf("refused acceptance created state: %v", statErr)
			}
		})
	}
}

func TestAcceptance_WaiverScopeIsRequestedEdition(t *testing.T) {
	t.Parallel()
	f := newCorrectionFixtureKind(t, correctionTexts(1), []int{1}, "article_label")
	s, err := f.l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	v := f.vision.Vision
	v.Code = "other"
	other := f.publishEdition(t, s, v, map[string][]byte{}, correctionTexts(1), strings.Repeat("4", 32), "article_label", []int{1})
	digest, err := findingDigest(checkFinding{Page: 1, Kind: "article_label", OCR: "7", PDF: "8", Note: "synthetic", AffectsStructure: "not_applicable"})
	if err != nil {
		t.Fatal(err)
	}
	pdf := v.PDFSHA256
	waivers := acceptanceWaivers(
		correctionWaiver(waiverBinding{Code: f.code, Version: f.version, PDFSHA256: pdf, CheckManifestSHA256: f.source}, correctionWaiverItem(digest, "8", "synthetic")),
		correctionWaiver(waiverBinding{Code: "other", Version: f.version, PDFSHA256: pdf, CheckManifestSHA256: other.source}, correctionWaiverItem(strings.Repeat("f", 64), "8", "synthetic")),
	)
	reg := f.acceptanceRegistry()
	accept := f.acceptor(t)
	if _, err = accept(reg, waivers, "other"); err == nil || !strings.Contains(err.Error(), "validate OCR waiver") {
		t.Fatalf("second edition coverage not checked when requested: %v", err)
	}
	run, err := accept(reg, waivers, f.code)
	if err != nil {
		t.Fatal(err)
	}
	files := acceptanceTree(t, f.work, run)
	want := acceptanceJSON(f.code, f.version, pdf, hashLine(f.vision.Manifest), f.source, "flagged", true, f.vision.Vision.Pages.SHA256)
	if len(files) != 2 || string(files["decision.json"]) != want {
		t.Fatalf("waived edition decision %s\nwant %s", files["decision.json"], want)
	}
	run, err = accept(reg, nil, f.code)
	if err != nil {
		t.Fatal(err)
	}
	files = acceptanceTree(t, f.work, run)
	want = acceptanceJSON(f.code, f.version, pdf, hashLine(f.vision.Manifest), f.source, "flagged", false, "")
	if len(files) != 1 || string(files["decision.json"]) != want {
		t.Fatalf("unwaived edition decision %s\nwant %s", files["decision.json"], want)
	}
}

func visionReading(t *testing.T, f *correctedFixture, digest string) *acceptanceReading {
	t.Helper()
	size, err := writeBundlePages(io.Discard, f.vision.Pages)
	if err != nil {
		t.Fatal(err)
	}
	return &acceptanceReading{rows: f.vision.Pages, ref: fileReference{SHA256: digest, Size: size}}
}

func TestAcceptance_DigestMismatchRefusedBeforePublish(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	wrong := strings.Repeat("0", 64)
	decision := func(digest string) []byte {
		return []byte(acceptanceJSON(f.code, f.version, f.vision.Vision.PDFSHA256, hashLine(f.vision.Manifest), f.source, "flagged", true, digest))
	}
	run := strings.Repeat("a", 32)
	if renamed, err := publishAcceptance(f.l, run, decision(wrong), visionReading(t, f, wrong)); renamed || err == nil || !strings.Contains(err.Error(), "resolved reading digest mismatch") {
		t.Fatalf("published a mismatched reading: %t %v", renamed, err)
	}
	if renamed, err := publishAcceptance(f.l, run, decision(f.vision.Vision.Pages.SHA256), visionReading(t, f, wrong)); renamed || err == nil {
		t.Fatal("published a decision that names another digest")
	}
	entries, err := os.ReadDir(filepath.Join(f.work, "ocr", "acceptance"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("acceptance entries after refusal: %v %v", entries, err)
	}
	good := decision(f.vision.Vision.Pages.SHA256)
	renamed, err := publishAcceptance(f.l, run, good, visionReading(t, f, f.vision.Vision.Pages.SHA256))
	if err != nil || !renamed {
		t.Fatalf("publish: %t %v", renamed, err)
	}
	if got := acceptanceTree(t, f.work, run)["resolved-pages.jsonl"]; hashLine(got) != f.vision.Vision.Pages.SHA256 {
		t.Fatal("streamed reading differs from the Vision page stream")
	}
	if renamed, err = publishAcceptance(f.l, run, good, visionReading(t, f, f.vision.Vision.Pages.SHA256)); renamed || err == nil {
		t.Fatalf("exclusive rename collision reported as this publish: %t %v", renamed, err)
	}
}

func TestAcceptance_ReturnsRunWhenPublishedBeforeFailure(t *testing.T) {
	f := newCorrectedFixture(t, false)
	parent := filepath.Join(f.work, "ocr", "acceptance")
	moved := filepath.Join(f.work, "moved")
	accept := f.acceptor(t)
	published := ""
	old := syncDirectory
	syncDirectory = func(d *os.File) error {
		entries, _ := os.ReadDir(parent)
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".") {
				published = entry.Name()
				if e := os.Rename(filepath.Join(parent, published), moved); e != nil {
					return e
				}
				return errors.New("synthetic sync failure")
			}
		}
		return old(d)
	}
	run, err := accept(f.acceptanceRegistry(), nil, f.code)
	syncDirectory = old
	if err == nil || run == "" || run != published {
		t.Fatalf("run %q published %q error %v", run, published, err)
	}
	if _, statErr := os.Stat(filepath.Join(moved, "decision.json")); statErr != nil {
		t.Fatal(statErr)
	}
	retry, err := accept(f.acceptanceRegistry(), nil, f.code)
	if err != nil || retry == run {
		t.Fatalf("retry %q: %v", retry, err)
	}
}

func TestAcceptance_RetrySyncsExistingDirectoryParent(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	root := filepath.Join(work, "ocr")
	if _, err := s.ensureChildDirectory(root, "acceptance"); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	synced := 0
	old := syncDirectory
	syncDirectory = func(d *os.File) error {
		if got, e := d.Stat(); e == nil && os.SameFile(got, want) {
			synced++
		}
		return old(d)
	}
	_, err = s.ensureChildDirectory(root, "acceptance")
	syncDirectory = old
	if err != nil || synced != 1 {
		t.Fatalf("existing directory parent synced %d times: %v", synced, err)
	}
}
