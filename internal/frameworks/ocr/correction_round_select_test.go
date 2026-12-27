package ocr

import (
	"slices"
	"testing"
)

func (f *roundFixture) selected(t *testing.T, waivers []byte) *captureCorrection {
	t.Helper()
	reg := f.captureRegistry()
	var parsed *waiverFile
	if waivers != nil {
		var err error
		if parsed, err = parseWaivers(waivers, reg); err != nil {
			t.Fatal(err)
		}
	}
	return f.captureRows(t, reg, 2, parsed)[0].correction
}

func (f *roundFixture) blockingWaiver(t *testing.T, record ledgerRecord, digest string) []byte {
	t.Helper()
	check, err := proofCorrectedCheck(f.l, record, f.visionKey, f.reg.Frameworks[0].OCR, f.reg.OCRProviderTerms)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := blockingFindings(check.result.Findings)
	if err != nil || len(findings) == 0 {
		t.Fatalf("no blocking findings: %v", err)
	}
	var items []string
	for _, finding := range findings {
		items = append(items, correctionWaiverItem(finding.FindingSHA256, "Section", "synthetic review"))
	}
	return correctionWaiver(waiverBinding{Code: f.code, Version: f.version, PDFSHA256: f.vision.Vision.PDFSHA256, CheckManifestSHA256: digest}, items...)
}

func assertSelected(t *testing.T, c *captureCorrection, record ledgerRecord, reading, source, check string, pages []string) {
	t.Helper()
	if c == nil {
		t.Fatalf("no correction selected, want ledger sequence %d", record.Sequence)
	}
	if c.record != record || c.choice.manifestSHA256 != reading || c.choice.sourceCheckManifestSHA256 != source || c.choice.checkManifestSHA256 != check || !c.choice.decision.Admitted || !c.choice.decision.Corrected {
		t.Fatalf("selected ledger sequence %d %+v, want %d", c.record.Sequence, c.choice, record.Sequence)
	}
	if pages != nil && !slices.Equal(c.choice.decision.Pages, pages) {
		t.Fatalf("selected pages %q, want %q", c.choice.decision.Pages, pages)
	}
}

func TestCorrectionRounds_SelectsPassingSecondRound(t *testing.T) {
	t.Parallel()
	f := newRoundFixture(t)
	source := f.visionCheck(t, map[int]roundFinding{1: {"article_label", "Article 7", "Article 7a"}})
	_, firstReading := f.correct(t, source)
	_, firstCheck := f.recheck(t, firstReading, map[int]roundFinding{2: {"article_label", "section", "Section"}})
	if c := f.selected(t, nil); c != nil {
		t.Fatalf("selected a reading with an unwaived blocking finding: %+v", c.choice)
	}
	second, secondReading := f.correct(t, firstCheck)
	_, secondCheck := f.recheck(t, secondReading, nil)
	c := f.selected(t, nil)
	assertSelected(t, c, second, secondReading, firstCheck, secondCheck, []string{"Article 7a section x", "Article 7 Section xx", "Article 7 section xxx"})
	kinds := make([]string, len(c.chain))
	digests := make([]string, len(c.chain))
	for i, b := range c.chain {
		kinds[i], digests[i] = b.kind, b.digest
	}
	if !slices.Equal(kinds, []string{"check", "corrected", "check"}) || !slices.Equal(digests, []string{source, firstReading, firstCheck}) {
		t.Fatalf("selected chain %v %v", kinds, digests)
	}
}

func TestCorrectionRounds_SkipsUnusableLaterRounds(t *testing.T) {
	t.Parallel()
	f := newRoundFixture(t)
	source := f.visionCheck(t, map[int]roundFinding{1: {"article_label", "Article 7", "Article 7a"}, 3: {"amount", "7", "9"}})
	first, firstReading := f.correct(t, source, "Article 7a")
	_, firstCheck := f.recheck(t, firstReading, map[int]roundFinding{2: {"date", "7", "8"}, 3: {"amount", "7", "6"}})
	assertSelected(t, f.selected(t, nil), first, firstReading, source, firstCheck, []string{"Article 7a section x", "Article 7 section xx", "Article 7 section xxx"})

	_, rejectedReading := f.correct(t, firstCheck, "8")
	f.recheck(t, rejectedReading, map[int]roundFinding{1: {"missing_text", "", "Annex"}})
	assertSelected(t, f.selected(t, nil), first, firstReading, source, firstCheck, nil)

	blocked, blockedReading := f.correct(t, firstCheck, "6")
	blockedRecord, blockedCheck := f.recheck(t, blockedReading, map[int]roundFinding{2: {"article_label", "section", "Section"}})
	assertSelected(t, f.selected(t, nil), first, firstReading, source, firstCheck, nil)
	waiver := f.blockingWaiver(t, blockedRecord, blockedCheck)
	assertSelected(t, f.selected(t, waiver), blocked, blockedReading, firstCheck, blockedCheck, []string{"Article 7a section x", "Article 7 section xx", "Article 6 section xxx"})

	deeper, deeperReading := f.correct(t, firstCheck)
	later, laterReading := f.correct(t, source)
	laterRecord, laterCheck := f.recheck(t, laterReading, nil)
	deeperRecord, _ := f.recheck(t, deeperReading, nil)
	if deeper.Sequence >= later.Sequence || laterRecord.Sequence >= deeperRecord.Sequence {
		t.Fatal("correction and re-check commit orders are not opposite")
	}
	assertSelected(t, f.selected(t, waiver), later, laterReading, source, laterCheck, []string{"Article 7a section x", "Article 7 section xx", "Article 9 section xxx"})
}
