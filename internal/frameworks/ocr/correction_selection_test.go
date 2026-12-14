package ocr

import (
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func correctionHex(n int64) string { return fmt.Sprintf("%064x", n) }

func correctionSourceCheck() string { return correctionHex(0x5c) }

func correctionCheckBinding(seq int64) waiverBinding {
	return waiverBinding{Code: "invented", Version: "1", PDFSHA256: strings.Repeat("a", 64), CheckManifestSHA256: correctionHex(0xc000 + seq)}
}

func correctionCheck(verdict string, wrong bool, findings ...checkFinding) *validatedCheck {
	return &validatedCheck{WrongDocument: wrong, Coverage: []checkCoverage{{Page: 1, Readable: true}}, Findings: append([]checkFinding{}, findings...), Verdict: verdict}
}

func testCorrection(seq int64, status string, check *validatedCheck) correctionCandidate {
	c := correctionCandidate{sequence: seq, manifestSHA256: correctionHex(0xa000 + seq), sourceCheckManifestSHA256: correctionSourceCheck(), checkStatus: status, pages: []bundlePage{{Page: 1, Text: fmt.Sprintf("corrected %d", seq), ImageSHA256: strings.Repeat("a", 64)}}}
	if check != nil {
		c.check = testBoundCheck(correctionCheckBinding(seq), check)
	}
	return c
}

func correctionWaiverItem(digest, reading, rationale string) string {
	return fmt.Sprintf("      - finding_sha256: '%s'\n        page_reading: '%s'\n        rationale: '%s'\n", digest, reading, rationale)
}

func correctionWaiver(b waiverBinding, items ...string) []byte {
	head := fmt.Sprintf("schema_version: 1\nwaivers:\n  - code: %s\n    version: '%s'\n    pdf_sha256: %s\n    check_manifest_sha256: %s\n", b.Code, b.Version, b.PDFSHA256, b.CheckManifestSHA256)
	if len(items) == 0 {
		return []byte(head + "    findings: []\n")
	}
	return []byte(head + "    findings:\n" + strings.Join(items, ""))
}

func TestSelectCorrection_Rule(t *testing.T) {
	correctionBlocking := checkFinding{Page: 1, Kind: "article_label", OCR: "A<", PDF: "B", AffectsStructure: "not_applicable"}
	correctionNonblocking := checkFinding{Page: 1, Kind: "date", OCR: "1", PDF: "2", AffectsStructure: "not_applicable"}
	clean := func() *validatedCheck { return correctionCheck("clean", false) }
	blocking := func() *validatedCheck {
		return correctionCheck("flagged", false, correctionBlocking, correctionNonblocking)
	}
	rejected := func() *validatedCheck { return correctionCheck("rejected", false, correctionBlocking) }
	good := correctionWaiverItem(waiverDigest, "B", "label only")
	blank := correctionWaiverItem(waiverDigest, "B", " ")
	otherPDF := correctionCheckBinding(5)
	otherPDF.PDFSHA256 = strings.Repeat("d", 64)
	sourceBinding := correctionCheckBinding(5)
	sourceBinding.CheckManifestSHA256 = correctionSourceCheck()
	shortCheck := testCorrection(9, "verified", blocking())
	shortCheck.pages = append(shortCheck.pages, bundlePage{Page: 2, Text: "second", ImageSHA256: strings.Repeat("a", 64)})
	unreadable := blocking()
	unreadable.Coverage[0].Readable = false
	cases := []struct {
		name        string
		candidates  []correctionCandidate
		waiver      []byte
		wantSeq     int64
		wantFlagged bool
		wantErr     bool
	}{
		{name: "no candidates uses Vision"},
		{name: "newest of several passing wins", candidates: []correctionCandidate{testCorrection(3, "verified", clean()), testCorrection(7, "verified", clean()), testCorrection(5, "verified", clean())}, wantSeq: 7},
		{name: "newest waived wins over older clean", candidates: []correctionCandidate{testCorrection(3, "verified", clean()), testCorrection(7, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(7), good), wantSeq: 7, wantFlagged: true},
		{name: "missing check uses Vision", candidates: []correctionCandidate{testCorrection(5, "missing", nil)}},
		{name: "invalid check uses Vision", candidates: []correctionCandidate{testCorrection(5, "invalid", nil)}},
		{name: "rejected check uses Vision", candidates: []correctionCandidate{testCorrection(5, "verified", rejected())}},
		{name: "unwaived blocking uses Vision", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}},
		{name: "incomplete coverage uses Vision", candidates: []correctionCandidate{func() correctionCandidate {
			c := testCorrection(5, "verified", clean())
			c.pages = append(c.pages, bundlePage{Page: 2, Text: "second", ImageSHA256: strings.Repeat("a", 64)})
			return c
		}()}},
		{name: "skips missing invalid rejected and unwaived to older clean", candidates: []correctionCandidate{testCorrection(9, "missing", nil), testCorrection(8, "invalid", nil), testCorrection(7, "verified", rejected()), testCorrection(6, "verified", blocking()), testCorrection(2, "verified", clean())}, wantSeq: 2},
		{name: "exact waiver passes flagged", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(5), good), wantSeq: 5, wantFlagged: true},
		{name: "nonblocking findings pass flagged without waiver", candidates: []correctionCandidate{testCorrection(5, "verified", correctionCheck("flagged", false, correctionNonblocking))}, wantSeq: 5, wantFlagged: true},
		{name: "blank rationale on chosen is an error", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(5), blank), wantErr: true},
		{name: "blank page reading on chosen is an error", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(5), correctionWaiverItem(waiverDigest, "　", "label only")), wantErr: true},
		{name: "unknown finding on chosen is an error", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(5), correctionWaiverItem(correctionHex(1), "B", "label only")), wantErr: true},
		{name: "empty coverage on chosen is an error", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(5)), wantErr: true},
		{name: "extra entry on chosen is an error", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(5), good, correctionWaiverItem(correctionHex(1), "B", "label only")), wantErr: true},
		{name: "duplicate entry on chosen is an error", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(5), good, good), wantErr: true},
		{name: "exact waiver on clean chosen is an error", candidates: []correctionCandidate{testCorrection(5, "verified", clean())}, waiver: correctionWaiver(correctionCheckBinding(5), good), wantErr: true},
		{name: "bad exact waiver on newest does not fall back", candidates: []correctionCandidate{testCorrection(2, "verified", clean()), testCorrection(9, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(9), blank), wantErr: true},
		{name: "bad waiver on skipped rejected newer is ignored", candidates: []correctionCandidate{testCorrection(9, "verified", rejected()), testCorrection(2, "verified", clean())}, waiver: correctionWaiver(correctionCheckBinding(9), blank), wantSeq: 2},
		{name: "bad waiver on skipped wrong document newer is ignored", candidates: []correctionCandidate{testCorrection(9, "verified", correctionCheck("rejected", true, correctionBlocking)), testCorrection(2, "verified", clean())}, waiver: correctionWaiver(correctionCheckBinding(9), blank), wantSeq: 2},
		{name: "bad waiver on inconsistent wrong document newer is ignored", candidates: []correctionCandidate{testCorrection(9, "verified", correctionCheck("flagged", true, correctionBlocking)), testCorrection(2, "verified", clean())}, waiver: correctionWaiver(correctionCheckBinding(9), blank), wantSeq: 2},
		{name: "bad waiver on skipped short coverage newer is ignored", candidates: []correctionCandidate{shortCheck, testCorrection(2, "verified", clean())}, waiver: correctionWaiver(correctionCheckBinding(9), blank), wantSeq: 2},
		{name: "bad waiver on skipped unreadable page newer is ignored", candidates: []correctionCandidate{testCorrection(9, "verified", unreadable), testCorrection(2, "verified", clean())}, waiver: correctionWaiver(correctionCheckBinding(9), blank), wantSeq: 2},
		{name: "bad waiver past the newest winner is not read", candidates: []correctionCandidate{testCorrection(2, "verified", blocking()), testCorrection(9, "verified", clean())}, waiver: correctionWaiver(correctionCheckBinding(2), blank), wantSeq: 9},
		{name: "source check waiver does not cover corrected check", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(sourceBinding, good)},
		{name: "older reading waiver does not cover newer reading", candidates: []correctionCandidate{testCorrection(9, "verified", blocking()), testCorrection(3, "verified", blocking())}, waiver: correctionWaiver(correctionCheckBinding(3), good), wantSeq: 3, wantFlagged: true},
		{name: "waiver for another PDF is ignored", candidates: []correctionCandidate{testCorrection(5, "verified", blocking())}, waiver: correctionWaiver(otherPDF, blank)},
	}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "invented", Version: "1"}}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var waivers *waiverFile
			if tc.waiver != nil {
				var err error
				if waivers, err = parseWaivers(tc.waiver, reg); err != nil {
					t.Fatal(err)
				}
			}
			choice, ok, err := selectCorrection(tc.candidates, waivers)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "validate OCR waiver") {
					t.Fatalf("accepted: %+v %v %v", choice, ok, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantSeq == 0 {
				if ok {
					t.Fatalf("chose %+v, want Vision", choice)
				}
				return
			}
			want := correctionChoice{manifestSHA256: correctionHex(0xa000 + tc.wantSeq), sourceCheckManifestSHA256: correctionSourceCheck(), checkManifestSHA256: correctionCheckBinding(tc.wantSeq).CheckManifestSHA256}
			if !ok || choice.manifestSHA256 != want.manifestSHA256 || choice.sourceCheckManifestSHA256 != want.sourceCheckManifestSHA256 || choice.checkManifestSHA256 != want.checkManifestSHA256 {
				t.Fatalf("chose %+v %v, want %+v", choice, ok, want)
			}
			if !choice.decision.Admitted || choice.decision.Flagged != tc.wantFlagged || len(choice.decision.Pages) != 1 || choice.decision.Pages[0] != fmt.Sprintf("corrected %d", tc.wantSeq) {
				t.Fatalf("decision %+v", choice.decision)
			}
		})
	}
}

func TestSelectCorrection_RefusesMalformedCandidates(t *testing.T) {
	cases := map[string]func(*correctionCandidate){
		"zero sequence":           func(c *correctionCandidate) { c.sequence = 0 },
		"duplicate sequence":      func(c *correctionCandidate) { c.sequence = 2 },
		"bad manifest digest":     func(c *correctionCandidate) { c.manifestSHA256 = strings.Repeat("A", 64) },
		"bad source digest":       func(c *correctionCandidate) { c.sourceCheckManifestSHA256 = "short" },
		"unknown status":          func(c *correctionCandidate) { c.checkStatus = "pending" },
		"verified without check":  func(c *correctionCandidate) { c.check = nil },
		"verified without result": func(c *correctionCandidate) { c.check.result = nil },
		"bad check digest":        func(c *correctionCandidate) { c.check.binding.CheckManifestSHA256 = "" },
		"check is its source":     func(c *correctionCandidate) { c.check.binding.CheckManifestSHA256 = c.sourceCheckManifestSHA256 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			bad := testCorrection(9, "verified", correctionCheck("rejected", false))
			mutate(&bad)
			candidates := []correctionCandidate{bad, testCorrection(2, "verified", correctionCheck("clean", false))}
			if choice, ok, err := selectCorrection(candidates, nil); err == nil {
				t.Fatalf("accepted: %+v %v", choice, ok)
			}
		})
	}
}

func TestSelectCorrection_LeavesInputOrder(t *testing.T) {
	candidates := []correctionCandidate{testCorrection(3, "verified", correctionCheck("clean", false)), testCorrection(7, "missing", nil)}
	if _, _, err := selectCorrection(candidates, nil); err != nil {
		t.Fatal(err)
	}
	if candidates[0].sequence != 3 || candidates[1].sequence != 7 {
		t.Fatalf("reordered input: %d %d", candidates[0].sequence, candidates[1].sequence)
	}
}
