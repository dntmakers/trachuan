package ocr

import (
	"os"
	"strings"
	"testing"
)

func (f *roundFixture) otherEdition(t *testing.T) *roundFixture {
	t.Helper()
	s, err := f.l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	v := f.vision.Vision
	v.Code = "other"
	e := f.publishEdition(t, s, v, map[string][]byte{}, roundTexts(), strings.Repeat("4", 32), "date", []int{1})
	other := *f.correctionFixture
	other.code, other.vision, other.visionKey, other.source, other.reg = "other", e.vision, e.visionKey, e.source, f.acceptanceRegistry()
	return &roundFixture{correctedFixture: &correctedFixture{correctionFixture: &other}, clock: f.clock}
}

func TestCorrectionRounds_IgnoresOtherEditionRechecks(t *testing.T) {
	f := newRoundFixture(t)
	other := f.otherEdition(t)
	c := f.firstRound(t)
	other.clock = f.clock
	_, otherReading := other.correct(t, other.source)
	otherCheck, otherDigest := other.recheck(t, otherReading, map[int]roundFinding{1: {"article_label", "section", "Section"}})
	f.clock = other.clock
	dir, err := agentBundlePath(f.l, otherCheck)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	second, _ := f.recoveredSecondRound(t, c)
	ocr, terms := f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms
	bound, err := proofCorrection(f.l, second, f.visionKey, ocr, terms)
	if err != nil || bound.depth != 2 {
		t.Fatalf("other edition's re-check blocked this edition's proof: %v", err)
	}
	if _, err = resolveCorrectionBase(f.l, other.visionKey, other.vision, otherDigest, ocr, terms); err == nil || !strings.Contains(err.Error(), "unsafe private path") {
		t.Fatalf("resolved a base from a re-check bundle with an unsafe mode: %v", err)
	}
}
