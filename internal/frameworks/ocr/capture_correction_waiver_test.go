package ocr

import (
	"context"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func (f *correctedFixture) legacyRegistry() *registry.Registry {
	reg := f.captureRegistry()
	ocr := *reg.Frameworks[0].OCR
	ocr.SchemaVersion, ocr.Correction = 2, nil
	reg.Frameworks[0].OCR = &ocr
	return reg
}

func (f *correctedFixture) sourceWaiver() []byte {
	return correctionWaiver(waiverBinding{Code: f.code, Version: f.version, PDFSHA256: f.vision.Vision.PDFSHA256, CheckManifestSHA256: f.source}, correctionWaiverItem(waiverDigest, "8", " "))
}

func TestFallbackDecision_OptInSkipsIneligibleWaiver(t *testing.T) {
	binding := correctionCheckBinding(5)
	blocking := checkFinding{Page: 1, Kind: "article_label", OCR: "A<", PDF: "B", AffectsStructure: "not_applicable"}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "invented", Version: "1"}}}
	waivers, err := parseWaivers(correctionWaiver(binding, correctionWaiverItem(waiverDigest, "B", " ")), reg)
	if err != nil {
		t.Fatal(err)
	}
	pages := []bundlePage{{Page: 1, Text: "vision", ImageSHA256: strings.Repeat("a", 64)}}
	short := correctionCheck("flagged", false, blocking)
	short.Coverage = nil
	for _, tc := range []struct {
		name  string
		check *validatedCheck
		pair  bool
	}{
		{"rejected", correctionCheck("rejected", false, blocking), true},
		{"incomplete", short, true},
		{"unusable Vision bundle", correctionCheck("flagged", false, blocking), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check := testBoundCheck(binding, tc.check)
			decision, err := fallbackDecision(check, pages, waivers, tc.pair, true)
			if err != nil || decision.Admitted {
				t.Fatalf("opt-in fallback: %+v %v", decision, err)
			}
			if _, err = fallbackDecision(check, pages, waivers, tc.pair, false); err == nil {
				t.Fatal("legacy selector ignored the exact waiver")
			}
		})
	}
}

func TestCaptureCorrection_UnusableVisionFallbackBlocks(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.opts.Renderer = &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: [][]byte{correctionJPEG(t, 7)}}
	waiver := f.sourceWaiver()
	s, err := f.sealWith(t, f.captureRegistry(), waiver, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.row.Vision.Status != "invalid" || s.row.Checker.Status != "verified" || s.row.correction != nil {
		t.Fatalf("row: %+v", s.row)
	}
	decisions, err := ocrGateVersion(s.out, s.reg, s.bound(), waiver, 2)
	if err != nil || decisions[EditionKey{Code: f.code, Version: f.version}].Admitted {
		t.Fatalf("replay: %+v %v", decisions, err)
	}
	if _, err = ocrGateVersion(s.out, f.legacyRegistry(), s.bound(), waiver, 2); err == nil {
		t.Fatal("legacy replay ignored the exact waiver")
	}
	managed := f.l.lock.path
	if err = f.l.Close(); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return f.at.Add(time.Hour) }
	local, err := localGateParsed(context.Background(), managed, f.work, f.captureRegistry(), waiver, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, clock)
	if err != nil || local[EditionKey{Code: f.code, Version: f.version}].Admitted {
		t.Fatalf("local gate: %+v %v", local, err)
	}
	if _, err = localGateParsed(context.Background(), managed, f.work, f.legacyRegistry(), waiver, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, clock); err == nil {
		t.Fatal("legacy local gate ignored the exact waiver")
	}
}

func TestCaptureCorrection_LegacyWaiverFailsAtParse(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	waiver := f.sourceWaiver()
	s, err := f.sealWith(t, f.legacyRegistry(), waiver, nil)
	if err != nil {
		t.Fatalf("snapshot failed on a legacy waiver: %v", err)
	}
	if _, err = ocrGateVersion(s.out, s.reg, s.bound(), waiver, 2); err == nil || !strings.Contains(err.Error(), "validate OCR waiver") {
		t.Fatalf("parse accepted the legacy waiver: %v", err)
	}
}
