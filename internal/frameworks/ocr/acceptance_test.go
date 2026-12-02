package ocr

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func (f *correctedFixture) acceptanceRegistry() *registry.Registry {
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

func (f *correctedFixture) accept(t *testing.T, reg *registry.Registry, waivers []byte) (string, error) {
	t.Helper()
	managed := f.l.lock.path
	if err := f.l.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		l, err := openLedgerAt(managed, f.work, f.at.Add(time.Hour))
		if err != nil {
			t.Errorf("reopen after acceptance: %v", err)
			return
		}
		_ = l.Close()
	})
	return acceptEdition(context.Background(), managed, f.work, reg, waivers, f.code, f.version, f.opts, func() time.Time { return f.at.Add(time.Hour) })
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

func TestAcceptance_WaiverScope(t *testing.T) {
	cases := []struct {
		name    string
		waivers func(f *correctedFixture) []byte
		want    string
	}{
		{"malformed shape", func(*correctedFixture) []byte { return []byte("schema_version: 1\nwaivers: []\nextra: 1\n") }, "parse OCR waivers"},
		{"unregistered edition", func(f *correctedFixture) []byte {
			return correctionWaiver(waiverBinding{Code: "missing", Version: f.version, PDFSHA256: strings.Repeat("a", 64), CheckManifestSHA256: strings.Repeat("b", 64)})
		}, "parse OCR waivers"},
		{"chosen check coverage", func(f *correctedFixture) []byte {
			return correctionWaiver(waiverBinding{Code: f.code, Version: f.version, PDFSHA256: f.vision.Vision.PDFSHA256, CheckManifestSHA256: f.source}, correctionWaiverItem(waiverDigest, "8", "synthetic"))
		}, "validate OCR waiver"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCorrectedFixture(t, false)
			_, err := f.accept(t, f.acceptanceRegistry(), tc.waivers(f))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("acceptance error %v, want %q", err, tc.want)
			}
			if _, statErr := os.Lstat(filepath.Join(f.work, "ocr", "acceptance")); !os.IsNotExist(statErr) {
				t.Fatalf("refused acceptance created state: %v", statErr)
			}
		})
	}
}

func TestAcceptance_DigestMismatchRefusedBeforePublish(t *testing.T) {
	f := newCorrectedFixture(t, false)
	pages, err := os.ReadFile(filepath.Join(f.work, "ocr", "vision", f.visionKey, "pages.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	decision := []byte(acceptanceJSON(f.code, f.version, f.vision.Vision.PDFSHA256, hashLine(f.vision.Manifest), f.source, "flagged", true, hashLine(pages)))
	run := strings.Repeat("a", 32)
	if err = publishAcceptance(f.l, run, decision, pages, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "resolved reading digest mismatch") {
		t.Fatalf("published a mismatched reading: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(f.work, "ocr", "acceptance"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("acceptance entries after refusal: %v %v", entries, err)
	}
	if err = publishAcceptance(f.l, run, decision, pages, hashLine(pages)); err != nil {
		t.Fatal(err)
	}
	if err = publishAcceptance(f.l, run, decision, pages, hashLine(pages)); err == nil {
		t.Fatal("replaced an existing acceptance directory")
	}
}
