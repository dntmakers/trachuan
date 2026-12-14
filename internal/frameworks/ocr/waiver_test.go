package ocr

import (
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

const waiverDigest = "cb4bc053414a7ce80b4d5f677cf3550b75dd09073afd09e18bfc5eb6e4614d8d"

func waiverFixture() (waiverBinding, validatedCheck, *registry.Registry) {
	return waiverBinding{Code: "invented", Version: "1", PDFSHA256: strings.Repeat("a", 64), CheckManifestSHA256: strings.Repeat("b", 64)}, validatedCheck{Verdict: "flagged", Coverage: []checkCoverage{{Page: 1, Readable: true}}, Findings: []checkFinding{{Page: 1, Kind: "article_label", OCR: "A<", PDF: "B", AffectsStructure: "not_applicable"}}}, &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "invented", Version: "1"}}}
}
func waiverYAML(b waiverBinding, digest, reading, rationale string) []byte {
	return []byte(fmt.Sprintf("schema_version: 1\nwaivers:\n  - code: %s\n    version: '%s'\n    pdf_sha256: %s\n    check_manifest_sha256: %s\n    findings:\n      - finding_sha256: '%s'\n        page_reading: '%s'\n        rationale: '%s'\n", b.Code, b.Version, b.PDFSHA256, b.CheckManifestSHA256, digest, reading, rationale))
}
func TestWaiverFindingAndQueue_Golden(t *testing.T) {
	b, c, _ := waiverFixture()
	digest, err := findingDigest(c.Findings[0])
	if err != nil || digest != waiverDigest {
		t.Fatalf("digest %q: %v", digest, err)
	}
	data, err := reviewQueue(b, c.Findings)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"schema_version":1,"code":"invented","version":"1","pdf_sha256":"%s","check_manifest_sha256":"%s","findings":[{"finding_sha256":"%s","page":1,"kind":"article_label"}]}`, b.PDFSHA256, b.CheckManifestSHA256, waiverDigest)
	if string(data) != want {
		t.Fatalf("queue %s", data)
	}
}
func TestWaiver_ExactAndStale(t *testing.T) {
	b, c, r := waiverFixture()
	data := waiverYAML(b, waiverDigest, "reading", "reason")
	w, err := parseWaivers(data, r)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := checkUsable(testBoundCheck(b, &c), 1, w)
	if err != nil || !ok {
		t.Fatalf("usable %v: %v", ok, err)
	}
	b.CheckManifestSHA256 = strings.Repeat("c", 64)
	ok, err = checkUsable(testBoundCheck(b, &c), 1, w)
	if err != nil || ok {
		t.Fatalf("stale %v: %v", ok, err)
	}
}
func TestWaiver_InvalidCoverage(t *testing.T) {
	b, c, r := waiverFixture()
	for _, tc := range []struct{ name, digest, reading, reason string }{{"digest", "bad", "x", "y"}, {"missing", "", "x", "y"}, {"reading", waiverDigest, " ", "y"}, {"reason", waiverDigest, "x", " "}} {
		t.Run(tc.name, func(t *testing.T) {
			w, err := parseWaivers(waiverYAML(b, tc.digest, tc.reading, tc.reason), r)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = checkUsable(testBoundCheck(b, &c), 1, w); err == nil {
				t.Fatal("accepted invalid waiver")
			}
		})
	}
	c.Findings = append(c.Findings, c.Findings[0])
	if _, err := checkUsable(testBoundCheck(b, &c), 1, nil); err == nil {
		t.Fatal("accepted duplicate findings")
	}
}
func TestWaiver_ParseRejectsInvalidShape(t *testing.T) {
	b, _, r := waiverFixture()
	good := string(waiverYAML(b, waiverDigest, "x", "y"))
	for _, data := range []string{strings.Replace(good, "schema_version: 1", "schema_version: 2", 1), strings.Replace(good, "schema_version: 1", "schema_version: null", 1), good + "unknown: 1\n", good + "---\nschema_version: 1\nwaivers: []\n", strings.Replace(good, "code: invented", "code: &x invented", 1), strings.Replace(good, "code: invented", "code: unknown", 1), good + "  - code: invented\n    version: '1'\n    pdf_sha256: " + b.PDFSHA256 + "\n    check_manifest_sha256: " + b.CheckManifestSHA256 + "\n    findings: []\n", string([]byte{0xff})} {
		if _, err := parseWaivers([]byte(data), r); err == nil {
			t.Fatalf("accepted %q", data)
		}
	}
}
func TestWaiver_MissingRejectedAndIncomplete(t *testing.T) {
	b, c, r := waiverFixture()
	w, err := parseWaivers(waiverYAML(b, waiverDigest, "x", "y"), r)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []*validatedCheck{nil, {Verdict: "rejected", Findings: c.Findings}, {Verdict: "flagged", Findings: c.Findings}} {
		ok, err := checkUsable(testBoundCheck(b, v), 1, w)
		if err != nil || ok {
			t.Fatalf("usable %v: %v", ok, err)
		}
	}
}

func TestWaiver_StaleCoverageIgnored(t *testing.T) {
	b, c, r := waiverFixture()
	w, err := parseWaivers(waiverYAML(b, "bad", " ", " "), r)
	if err != nil {
		t.Fatal(err)
	}
	b.PDFSHA256 = strings.Repeat("c", 64)
	if ok, err := checkUsable(testBoundCheck(b, &c), 1, w); err != nil || ok {
		t.Fatalf("stale coverage: %v %v", ok, err)
	}
}
func TestWaiver_DuplicateAndExtraCoverage(t *testing.T) {
	b, c, r := waiverFixture()
	data := string(waiverYAML(b, waiverDigest, "x", "y"))
	item := fmt.Sprintf("      - finding_sha256: '%s'\n        page_reading: 'x'\n        rationale: 'y'\n", waiverDigest)
	for _, input := range []string{data + item, strings.Replace(data, waiverDigest, strings.Repeat("f", 64), 1), strings.Replace(data, "    findings:\n"+item, "    findings: []\n", 1)} {
		w, err := parseWaivers([]byte(input), r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = checkUsable(testBoundCheck(b, &c), 1, w); err == nil {
			t.Fatal("accepted non-exact coverage")
		}
	}
}
func TestWaiver_BlockingKinds(t *testing.T) {
	for _, tc := range []struct {
		kind, structure string
		want            bool
	}{{"article_label", "not_applicable", true}, {"document_number", "not_applicable", true}, {"missing_text", "yes", true}, {"missing_text", "uncertain", true}, {"missing_text", "no", false}, {"extra_text", "yes", true}, {"extra_text", "uncertain", true}, {"extra_text", "no", false}, {"date", "not_applicable", false}, {"amount", "not_applicable", false}} {
		t.Run(tc.kind+tc.structure, func(t *testing.T) {
			if got := blockingFinding(checkFinding{Kind: tc.kind, AffectsStructure: tc.structure}); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}
func TestWaiver_QueueEmptyAndSort(t *testing.T) {
	b, c, _ := waiverFixture()
	result, err := reviewQueue(b, nil)
	if err != nil || !strings.HasSuffix(string(result), `"findings":[]}`) {
		t.Fatalf("empty queue %s %v", result, err)
	}
	f := c.Findings[0]
	f.Page = 2
	result, err = reviewQueue(b, []checkFinding{f, c.Findings[0]})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"schema_version":1,"code":"invented","version":"1","pdf_sha256":"%s","check_manifest_sha256":"%s","findings":[{"finding_sha256":"%s","page":1,"kind":"article_label"},{"finding_sha256":"69141a67c8e200080fe6fd443a0526b696b2924b10ab553ff74936403694e1d7","page":2,"kind":"article_label"}]}`, b.PDFSHA256, b.CheckManifestSHA256, waiverDigest)
	if string(result) != want {
		t.Fatalf("wrong queue %s", result)
	}
}
func TestWaiver_YAMLSafety(t *testing.T) {
	b, _, r := waiverFixture()
	good := string(waiverYAML(b, waiverDigest, "x", "y"))
	cases := []string{
		strings.Replace(good, "code: invented", "code: !!str invented", 1),
		strings.Replace(good, "code: invented", "code: &a invented\n    version: *a", 1),
		strings.Replace(good, "code: invented", "<<: {code: invented}", 1),
		strings.Replace(good, "code: invented", "code: invented\n    code: invented", 1),
		strings.Replace(good, "version: '1'", "version: 1", 1),
		strings.Replace(good, "page_reading: 'x'", "page_reading: null", 1),
		strings.Replace(good, "    findings:", "    unexpected: 1\n    findings:", 1),
		strings.Replace(good, "    findings:\n      - finding_sha256: '"+waiverDigest+"'\n        page_reading: 'x'\n        rationale: 'y'\n", "    findings: null\n", 1),
		strings.Replace(good, b.PDFSHA256, strings.Repeat("A", 64), 1),
	}
	for _, input := range cases {
		if _, err := parseWaivers([]byte(input), r); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}
func TestWaiver_CheckCompleteness(t *testing.T) {
	b, c, _ := waiverFixture()
	c.Findings = nil
	c.Verdict = "clean"
	if ok, err := checkUsable(testBoundCheck(b, &c), 1, nil); err != nil || !ok {
		t.Fatalf("clean %v %v", ok, err)
	}
	if ok, err := checkUsable(testBoundCheck(b, &c), 2, nil); err != nil || ok {
		t.Fatalf("incomplete %v %v", ok, err)
	}
	c.Coverage = []checkCoverage{{Page: 2, Readable: true}, {Page: 1, Readable: true}}
	if ok, err := checkUsable(testBoundCheck(b, &c), 2, nil); err != nil || !ok {
		t.Fatalf("unordered coverage %v %v", ok, err)
	}
}

func TestWaiver_MissingManifestBlocksCleanCheck(t *testing.T) {
	b, c, _ := waiverFixture()
	b.CheckManifestSHA256 = ""
	c.Verdict = "clean"
	c.Findings = nil
	if ok, err := checkUsable(testBoundCheck(b, &c), 1, nil); err != nil || ok {
		t.Fatalf("missing manifest: %v %v", ok, err)
	}
}

func TestWaiver_FindingOrderAndUnicodeWhitespace(t *testing.T) {
	b, c, r := waiverFixture()
	second := checkFinding{Page: 1, Kind: "document_number", OCR: "X", PDF: "Y", AffectsStructure: "not_applicable"}
	digest, err := findingDigest(second)
	if err != nil || digest != "f545565c0c6d6e484f24b51f884b6101fdcada24792d1e4564640e8c43b7500b" {
		t.Fatalf("digest %q: %v", digest, err)
	}
	queue, err := reviewQueue(b, []checkFinding{second, c.Findings[0]})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"schema_version":1,"code":"invented","version":"1","pdf_sha256":"%s","check_manifest_sha256":"%s","findings":[{"finding_sha256":"%s","page":1,"kind":"article_label"},{"finding_sha256":"f545565c0c6d6e484f24b51f884b6101fdcada24792d1e4564640e8c43b7500b","page":1,"kind":"document_number"}]}`, b.PDFSHA256, b.CheckManifestSHA256, waiverDigest)
	if string(queue) != want {
		t.Fatalf("queue order: %s", queue)
	}
	w, err := parseWaivers(waiverYAML(b, waiverDigest, " ", "reason"), r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = checkUsable(testBoundCheck(b, &c), 1, w); err == nil {
		t.Fatal("accepted Unicode whitespace reading")
	}
}

func TestFindingDigest_RejectsInvalidUTF8(t *testing.T) {
	_, c, _ := waiverFixture()
	for _, field := range []string{"kind", "ocr", "pdf", "note", "structure"} {
		f := c.Findings[0]
		invalid := string([]byte{0xff})
		switch field {
		case "kind":
			f.Kind = invalid
		case "ocr":
			f.OCR = invalid
		case "pdf":
			f.PDF = invalid
		case "note":
			f.Note = invalid
		case "structure":
			f.AffectsStructure = invalid
		}
		if _, err := findingDigest(f); err == nil {
			t.Errorf("accepted invalid UTF-8 in %s", field)
		}
	}
}

func testBoundCheck(b waiverBinding, check *validatedCheck) *boundCheck {
	return newBoundCheck(checkManifest{Code: b.Code, Version: b.Version, PDFSHA256: b.PDFSHA256}, b.CheckManifestSHA256, check)
}

func TestFindingDigest_PreservesDistinctFields(t *testing.T) {
	f := checkFinding{Page: 7, Kind: "article_label", OCR: " é < ", PDF: " β ", Note: " note\n ", AffectsStructure: "not_applicable"}
	got, err := findingDigest(f)
	if err != nil || got != "bac4c3df3fa055545acde591d28df4d3a433baf8f4d6b79d7f583c4171245f60" {
		t.Fatalf("digest %q: %v", got, err)
	}
}
func TestWaiver_RejectsFullCoverageRejectedCheck(t *testing.T) {
	b, c, r := waiverFixture()
	w, err := parseWaivers(waiverYAML(b, waiverDigest, "x", "y"), r)
	if err != nil {
		t.Fatal(err)
	}
	c.Verdict = "rejected"
	if ok, err := checkUsable(testBoundCheck(b, &c), 1, w); err != nil || ok {
		t.Fatalf("rejected check usable %v: %v", ok, err)
	}
}
func TestWaiver_DuplicateDigestWithTwoFindings(t *testing.T) {
	b, c, r := waiverFixture()
	c.Findings = append(c.Findings, checkFinding{Page: 1, Kind: "document_number", OCR: "X", PDF: "Y", AffectsStructure: "not_applicable"})
	item := fmt.Sprintf("      - finding_sha256: '%s'\n        page_reading: 'x'\n        rationale: 'y'\n", waiverDigest)
	w, err := parseWaivers(append(waiverYAML(b, waiverDigest, "x", "y"), []byte(item)...), r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = checkUsable(testBoundCheck(b, &c), 1, w); err == nil {
		t.Fatal("accepted duplicate waiver digest")
	}
}
func TestWaiver_DifferentEditionIsStale(t *testing.T) {
	b, c, r := waiverFixture()
	w, err := parseWaivers(waiverYAML(b, waiverDigest, "x", "y"), r)
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []waiverBinding{{Code: "another", Version: b.Version, PDFSHA256: b.PDFSHA256, CheckManifestSHA256: b.CheckManifestSHA256}, {Code: b.Code, Version: "2", PDFSHA256: b.PDFSHA256, CheckManifestSHA256: b.CheckManifestSHA256}} {
		if ok, err := checkUsable(testBoundCheck(other, &c), 1, w); err != nil || ok {
			t.Fatalf("different edition usable %v: %v", ok, err)
		}
	}
}

func TestFindingDigest_StructuralFinding(t *testing.T) {
	f := checkFinding{Page: 8, Kind: "extra_text", OCR: " é < ", PDF: "", Note: " evidence ", AffectsStructure: "uncertain"}
	got, err := findingDigest(f)
	if err != nil || got != "ae261101fee9402b539a78551d4bfb089a3b206ae174d8885f92ade321367903" {
		t.Fatalf("digest %q: %v", got, err)
	}
}
