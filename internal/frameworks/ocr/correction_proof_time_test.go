package ocr

import (
	"testing"
	"time"
)

func TestCorrectionProofTime_UsesLatestVerifiedTerminal(t *testing.T) {
	t.Parallel()
	f := newCorrectionFixture(t, correctionTexts(2), []int{1})
	_, source, err := resolveCorrectionSourceBundle(f.l, f.visionKey, hashLine(f.vision.Manifest), f.source, f.reg.Frameworks[0].OCR.Checkers, f.reg.OCRProviderTerms)
	if err != nil {
		t.Fatal(err)
	}
	late := f.sourceAt.Add(time.Hour)
	changed := false
	for i := range f.l.records {
		if f.l.records[i].Kind == "page" && !changed {
			f.l.records[i].At = late.Format(time.RFC3339Nano)
			changed = true
		}
	}
	if !changed {
		t.Fatal("missing Vision page completion")
	}
	at, _, err := latestProofRecord(f.l, f.visionKey, f.vision.Vision.Ledger, source)
	if err != nil || !at.Equal(late) {
		t.Fatalf("latest=%v want=%v err=%v", at, late, err)
	}
	in := correctionInput{inputAt: at, termsStart: f.t0, termsEnd: late.Add(time.Hour)}
	start, end := correctionReceiptWindow(in, late.Add(30*time.Minute))
	if !start.Equal(late) || !end.After(late) {
		t.Fatalf("receipt window %v to %v", start, end)
	}
	if !f.sourceAt.Add(30 * time.Minute).Before(start) {
		t.Fatal("accepted receipt from before the latest terminal")
	}
}
