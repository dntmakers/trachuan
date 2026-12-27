package ocr

import (
	"fmt"
	"strings"
	"testing"
)

func TestCorrectionEditBasic(t *testing.T) {
	f := checkFinding{Page: 1, Kind: "amount", OCR: "7", PDF: "8"}
	d, _ := findingDigest(f)
	pages := []bundlePage{{Page: 1, Text: "A 7 B", ImageSHA256: strings.Repeat("a", 64)}}
	edits := []correctionEdit{{Page: 1, FindingSHA256: d, Before: "7", After: "8", AnchorSide: "none"}}
	rows, got, digest, err := proveCorrectionEdits(pages, []checkFinding{f}, edits)
	if err != nil || len(rows) != 1 || rows[0].Start != 2 || rows[0].End != 3 || got[0].Text != "A 8 B" {
		t.Fatalf("rows=%+v pages=%+v err=%v", rows, got, err)
	}
	_, want, _ := encodeBundlePages(got)
	if digest != want {
		t.Fatalf("digest %q != %q", digest, want)
	}
}

func TestCorrectionEditCases(t *testing.T) {
	cases := []struct {
		name, text                  string
		f                           checkFinding
		before, after, side, anchor string
		ok                          bool
		want                        string
	}{
		{"collapsed", "A\t\n7 B", checkFinding{Kind: "amount", OCR: "A 7", PDF: "Z"}, "A\t\n7", "Z", "none", "", true, "Z B"},
		{"overlap ambiguous", "aaa", checkFinding{Kind: "amount", OCR: "aa", PDF: "b"}, "aa", "b", "none", "", false, ""},
		{"overlap anchor", "aaa", checkFinding{Kind: "amount", OCR: "aa", PDF: "b"}, "aa", "b", "before", "a", true, "ab"},
		{"wrong before", "A 7 B", checkFinding{Kind: "amount", OCR: "7", PDF: "8"}, " 7", "8", "none", "", false, ""},
		{"edge whitespace", "A 7 B", checkFinding{Kind: "amount", OCR: "7", PDF: " 8 "}, "7", " 8 ", "none", "", false, ""},
		{"extra", "A 7 B", checkFinding{Kind: "extra_text", OCR: "7", PDF: " \n"}, "7", "", "none", "", true, "A  B"},
		{"insert separators", "AB", checkFinding{Kind: "missing_text", PDF: "X"}, "", " X ", "before", "A", true, "A X B"},
		{"insert invalid separator", "A B", checkFinding{Kind: "missing_text", PDF: "X"}, "", "X ", "before", "A", false, ""},
		{"empty page", "", checkFinding{Kind: "missing_text", PDF: "X"}, "", "X", "none", "", true, "X"},
		{"unicode differs", "é", checkFinding{Kind: "amount", OCR: "é", PDF: "X"}, "é", "X", "none", "", false, ""},
		{"no change", "7", checkFinding{Kind: "amount", OCR: "7", PDF: "7"}, "7", "7", "none", "", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.f.Page = 1
			d, _ := findingDigest(tc.f)
			pages := []bundlePage{{Page: 1, Text: tc.text, ImageSHA256: strings.Repeat("a", 64)}}
			_, out, _, err := proveCorrectionEdits(pages, []checkFinding{tc.f}, []correctionEdit{{Page: 1, FindingSHA256: d, Before: tc.before, After: tc.after, AnchorSide: tc.side, Anchor: tc.anchor}})
			if (err == nil) != tc.ok {
				t.Fatalf("error: %v", err)
			}
			if err == nil && out[0].Text != tc.want {
				t.Fatalf("got %q want %q", out[0].Text, tc.want)
			}
		})
	}
}

func TestCorrectionEditAtomicConflicts(t *testing.T) {
	pages := []bundlePage{{Page: 1, Text: "abc", ImageSHA256: strings.Repeat("a", 64)}, {Page: 2, Text: "", ImageSHA256: strings.Repeat("b", 64)}}
	f := checkFinding{Page: 1, Kind: "amount", OCR: "ab", PDF: "X"}
	g := checkFinding{Page: 1, Kind: "amount", OCR: "bc", PDF: "Y"}
	d, _ := findingDigest(f)
	h, _ := findingDigest(g)
	a := correctionEdit{Page: 1, FindingSHA256: d, Before: "ab", After: "X", AnchorSide: "none"}
	b := correctionEdit{Page: 1, FindingSHA256: h, Before: "bc", After: "Y", AnchorSide: "none"}
	for _, edits := range [][]correctionEdit{{a, b}, {a, a}, {a, {Page: 2, FindingSHA256: h, Before: "bc", After: "Y", AnchorSide: "none"}}, {a, {Page: 1, FindingSHA256: "unknown"}}} {
		rows, out, digest, err := proveCorrectionEdits(pages, []checkFinding{f, g}, edits)
		if err == nil || rows != nil || out != nil || digest != "" {
			t.Fatalf("partial result: %v %v %q %v", rows, out, digest, err)
		}
	}
}

func TestCorrectionEditLimitsAndBlankPage(t *testing.T) {
	image := strings.Repeat("a", 64)
	f := checkFinding{Page: 1, Kind: "missing_text", PDF: "X"}
	d, _ := findingDigest(f)
	edit := correctionEdit{Page: 1, FindingSHA256: d, After: "X", AnchorSide: "none"}
	pages := []bundlePage{{Page: 1, Text: "", ImageSHA256: image}}
	other := checkFinding{Page: 1, Kind: "missing_text", PDF: "Y"}
	if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{f, other}, []correctionEdit{edit}); err == nil {
		t.Fatal("accepted multiple findings on blank page")
	}
}

func TestCorrectionEditOutputOrdering(t *testing.T) {
	pages := []bundlePage{{Page: 1, Text: "1 2", ImageSHA256: strings.Repeat("a", 64)}}
	a := checkFinding{Page: 1, Kind: "amount", OCR: "1", PDF: "3"}
	b := checkFinding{Page: 1, Kind: "amount", OCR: "2", PDF: "4"}
	da, _ := findingDigest(a)
	db, _ := findingDigest(b)
	rows, out, _, err := proveCorrectionEdits(pages, []checkFinding{a, b}, []correctionEdit{{Page: 1, FindingSHA256: db, Before: "2", After: "4", AnchorSide: "none"}, {Page: 1, FindingSHA256: da, Before: "1", After: "3", AnchorSide: "none"}})
	if err != nil || len(rows) != 2 || rows[0].Start != 0 || rows[1].Start != 2 || out[0].Text != "3 4" || pages[0].Text != "1 2" {
		t.Fatalf("rows=%+v pages=%+v err=%v", rows, out, err)
	}
}

func TestCorrectionEditInsertionConflicts(t *testing.T) {
	pages := []bundlePage{{Page: 1, Text: "abcd", ImageSHA256: strings.Repeat("a", 64)}}
	a := checkFinding{Page: 1, Kind: "amount", OCR: "bc", PDF: "z"}
	b := checkFinding{Page: 1, Kind: "missing_text", PDF: "X"}
	c := checkFinding{Page: 1, Kind: "missing_text", PDF: "Y"}
	da, _ := findingDigest(a)
	db, _ := findingDigest(b)
	dc, _ := findingDigest(c)
	rangeEdit := correctionEdit{Page: 1, FindingSHA256: da, Before: "bc", After: "z", AnchorSide: "none"}
	insert := correctionEdit{Page: 1, FindingSHA256: db, After: "X", AnchorSide: "before", Anchor: "ab"}
	second := correctionEdit{Page: 1, FindingSHA256: dc, After: "Y", AnchorSide: "before", Anchor: "ab"}
	for _, edits := range [][]correctionEdit{{rangeEdit, insert}, {insert, second}} {
		if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{a, b, c}, edits); err == nil {
			t.Fatal("accepted conflicting edits")
		}
	}
	insert.Anchor = "a"
	if _, out, _, err := proveCorrectionEdits(pages, []checkFinding{a, b, c}, []correctionEdit{rangeEdit, insert}); err != nil || out[0].Text != "aXzd" {
		t.Fatalf("boundary insertion: %v %v", out, err)
	}
}

func TestCorrectionEditPageLimit(t *testing.T) {
	pages := []bundlePage{{Page: 1, ImageSHA256: strings.Repeat("a", 64)}}
	findings := make([]checkFinding, 65)
	edits := make([]correctionEdit, 65)
	for i := range findings {
		quote := fmt.Sprintf("x%03d", i)
		pages[0].Text += quote + " "
		findings[i] = checkFinding{Page: 1, Kind: "amount", OCR: quote, PDF: "b"}
		digest, _ := findingDigest(findings[i])
		edits[i] = correctionEdit{Page: 1, FindingSHA256: digest, Before: quote, After: "b", AnchorSide: "none"}
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits[:64]); err != nil {
		t.Fatalf("64 edits: %v", err)
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits); err == nil {
		t.Fatal("accepted more than 64 edits on one page")
	}
}

func TestCorrectionEditReviewCases(t *testing.T) {
	cases := []struct {
		name, text string
		f          checkFinding
		e          correctionEdit
	}{
		{"wrong anchor", "A7", checkFinding{Kind: "amount", OCR: "7", PDF: "8"}, correctionEdit{Before: "7", After: "8", AnchorSide: "before", Anchor: "B"}},
		{"ambiguous anchor", "A7 A7", checkFinding{Kind: "amount", OCR: "7", PDF: "8"}, correctionEdit{Before: "7", After: "8", AnchorSide: "before", Anchor: "A"}},
		{"wrong quote", "7", checkFinding{Kind: "amount", OCR: "7", PDF: "8"}, correctionEdit{Before: "7", After: "9", AnchorSide: "none"}},
		{"missing neighbor", "A", checkFinding{Kind: "missing_text", PDF: "X"}, correctionEdit{After: "X ", AnchorSide: "before", Anchor: "A"}},
		{"bad utf8", "7", checkFinding{Kind: "amount", OCR: "7", PDF: "8"}, correctionEdit{Before: "7", After: "\xff", AnchorSide: "none"}},
		{"nul", "\x007", checkFinding{Kind: "amount", OCR: "7", PDF: "8"}, correctionEdit{Before: "7", After: "8", AnchorSide: "before", Anchor: "\x00"}},
		{"all empty", "7", checkFinding{Kind: "extra_text", OCR: "7"}, correctionEdit{Before: "7", AnchorSide: "none"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.f.Page = 1
			d, _ := findingDigest(tc.f)
			tc.e.Page = 1
			tc.e.FindingSHA256 = d
			pages := []bundlePage{{Page: 1, Text: tc.text, ImageSHA256: strings.Repeat("a", 64)}}
			if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{tc.f}, []correctionEdit{tc.e}); err == nil {
				t.Fatal("accepted invalid edit")
			}
		})
	}
}

func TestCorrectionEditAdjacentWhitespace(t *testing.T) {
	pages := []bundlePage{{Page: 1, Text: "AB", ImageSHA256: strings.Repeat("a", 64)}}
	a := checkFinding{Page: 1, Kind: "amount", OCR: "A", PDF: "X "}
	b := checkFinding{Page: 1, Kind: "amount", OCR: "B", PDF: " Y"}
	da, _ := findingDigest(a)
	db, _ := findingDigest(b)
	edits := []correctionEdit{{Page: 1, FindingSHA256: da, Before: "A", After: "X ", AnchorSide: "none"}, {Page: 1, FindingSHA256: db, Before: "B", After: " Y", AnchorSide: "none"}}
	if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{a, b}, edits); err == nil {
		t.Fatal("accepted adjacent whitespace")
	}
}

func TestCorrectionEditFixedPageDigest(t *testing.T) {
	image := strings.Repeat("a", 64)
	pages := []bundlePage{{Page: 1, Text: "7", ImageSHA256: image}, {Page: 2, Text: "", ImageSHA256: image}, {Page: 3, Text: "untouched", ImageSHA256: image}}
	f := checkFinding{Page: 1, Kind: "amount", OCR: "7", PDF: "8"}
	d, _ := findingDigest(f)
	_, _, digest, err := proveCorrectionEdits(pages, []checkFinding{f}, []correctionEdit{{Page: 1, FindingSHA256: d, Before: "7", After: "8", AnchorSide: "none"}})
	stream := "{\"page\":1,\"text\":\"8\",\"image_sha256\":\"" + image + "\"}\n{\"page\":2,\"text\":\"\",\"image_sha256\":\"" + image + "\"}\n{\"page\":3,\"text\":\"untouched\",\"image_sha256\":\"" + image + "\"}\n"
	if err != nil || digest != hashLine([]byte(stream)) {
		t.Fatalf("digest=%s err=%v", digest, err)
	}
}

func TestCorrectionEditStringBounds(t *testing.T) {
	for _, field := range []string{"before", "after", "anchor"} {
		t.Run(field, func(t *testing.T) {
			big := strings.Repeat("x", 4097)
			f := checkFinding{Page: 1, Kind: "amount", OCR: "7", PDF: "8"}
			text := "A7"
			e := correctionEdit{Page: 1, Before: "7", After: "8", AnchorSide: "none"}
			switch field {
			case "before":
				f.OCR = big
				e.Before = big
				text = big
			case "after":
				f.PDF = big
				e.After = big
			case "anchor":
				text = big + "7"
				e.AnchorSide = "before"
				e.Anchor = big
			}
			d, _ := findingDigest(f)
			e.FindingSHA256 = d
			pages := []bundlePage{{Page: 1, Text: text, ImageSHA256: strings.Repeat("a", 64)}}
			if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{f}, []correctionEdit{e}); err == nil {
				t.Fatal("accepted oversized string")
			}
		})
	}
}
func TestCorrectionEditFinalPageBounds(t *testing.T) {
	text := strings.Repeat("x", maxPageTextBytes)
	f := checkFinding{Page: 1, Kind: "missing_text", PDF: "Y"}
	d, _ := findingDigest(f)
	pages := []bundlePage{{Page: 1, Text: text, ImageSHA256: strings.Repeat("a", 64)}}
	if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{f}, []correctionEdit{{Page: 1, FindingSHA256: d, After: "Y", AnchorSide: "after", Anchor: text[:4096] + "z"}}); err == nil {
		t.Fatal("accepted invalid anchor")
	}
	pages[0].Text = "a" + text[1:]
	if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{f}, []correctionEdit{{Page: 1, FindingSHA256: d, After: "Y", AnchorSide: "after", Anchor: "a"}}); err == nil {
		t.Fatal("accepted oversized result")
	}
}
func TestCorrectionEditsCancel(t *testing.T) {
	pages := []bundlePage{{Page: 1, Text: "A", ImageSHA256: strings.Repeat("a", 64)}}
	a := checkFinding{Page: 1, Kind: "extra_text", OCR: "A"}
	b := checkFinding{Page: 1, Kind: "missing_text", PDF: "A"}
	da, _ := findingDigest(a)
	db, _ := findingDigest(b)
	edits := []correctionEdit{{Page: 1, FindingSHA256: da, Before: "A", AnchorSide: "none"}, {Page: 1, FindingSHA256: db, After: "A", AnchorSide: "after", Anchor: "A"}}
	if _, _, _, err := proveCorrectionEdits(pages, []checkFinding{a, b}, edits); err == nil {
		t.Fatal("accepted unchanged page")
	}
}

func TestCorrectionEditRunLimit(t *testing.T) {
	pages := make([]bundlePage, 17)
	var findings []checkFinding
	var edits []correctionEdit
	for p := range pages {
		pages[p] = bundlePage{Page: p + 1, ImageSHA256: strings.Repeat("a", 64)}
		for i := 0; i < 61; i++ {
			if len(edits) == 1025 {
				break
			}
			quote := fmt.Sprintf("x%03d", i)
			pages[p].Text += quote + " "
			f := checkFinding{Page: p + 1, Kind: "amount", OCR: quote, PDF: "b"}
			d, _ := findingDigest(f)
			findings = append(findings, f)
			edits = append(edits, correctionEdit{Page: p + 1, FindingSHA256: d, Before: quote, After: "b", AnchorSide: "none"})
		}
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits[:1024]); err != nil {
		t.Fatalf("1024 edits: %v", err)
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits); err == nil {
		t.Fatal("accepted 1025 edits")
	}
}

func TestCorrectionEditEscapedRowsLimit(t *testing.T) {
	t.Parallel()
	pages := make([]bundlePage, 17)
	var findings []checkFinding
	var edits []correctionEdit
	replacement := strings.Repeat("\x01", 4095) + "X"
	for p := range pages {
		pages[p] = bundlePage{Page: p + 1, ImageSHA256: strings.Repeat("a", 64)}
		for i := 0; i < 61; i++ {
			if len(edits) == 1024 {
				break
			}
			quote := fmt.Sprintf("x%03d", i)
			pages[p].Text += quote + " "
			f := checkFinding{Page: p + 1, Kind: "amount", OCR: quote, PDF: replacement}
			d, _ := findingDigest(f)
			findings = append(findings, f)
			edits = append(edits, correctionEdit{Page: p + 1, FindingSHA256: d, Before: quote, After: replacement, AnchorSide: "none"})
		}
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits[:600]); err != nil {
		t.Fatalf("below escaped size limit: %v", err)
	}
	if _, _, _, err := proveCorrectionEdits(pages, findings, edits); err == nil {
		t.Fatal("accepted oversized escaped rows")
	}
}
func TestCorrectionEditInputBounds(t *testing.T) {
	f := checkFinding{Page: 1, Kind: "amount", OCR: "7", PDF: "8"}
	d, _ := findingDigest(f)
	edit := correctionEdit{Page: 1, FindingSHA256: d, Before: "7", After: "8", AnchorSide: "none"}
	page := bundlePage{Page: 1, Text: "7", ImageSHA256: strings.Repeat("a", 64)}
	tooMany := make([]bundlePage, maxPages+1)
	for i := range tooMany {
		tooMany[i] = page
		tooMany[i].Page = i + 1
	}
	if _, _, _, err := proveCorrectionEdits(tooMany, []checkFinding{f}, []correctionEdit{edit}); err == nil {
		t.Fatal("accepted too many pages")
	}
	page.Text = "7" + strings.Repeat("x", maxPageTextBytes)
	f = checkFinding{Page: 1, Kind: "extra_text", OCR: "7"}
	d, _ = findingDigest(f)
	edit = correctionEdit{Page: 1, FindingSHA256: d, Before: "7", AnchorSide: "none"}
	if _, _, _, err := proveCorrectionEdits([]bundlePage{page}, []checkFinding{f}, []correctionEdit{edit}); err == nil {
		t.Fatal("accepted oversized page")
	}
}
func TestCorrectionEditOverlappingAnchor(t *testing.T) {
	f := checkFinding{Page: 1, Kind: "missing_text", PDF: "X"}
	d, _ := findingDigest(f)
	page := bundlePage{Page: 1, Text: "aaa", ImageSHA256: strings.Repeat("a", 64)}
	if _, _, _, err := proveCorrectionEdits([]bundlePage{page}, []checkFinding{f}, []correctionEdit{{Page: 1, FindingSHA256: d, After: "X", AnchorSide: "before", Anchor: "aa"}}); err == nil {
		t.Fatal("accepted overlapping anchors")
	}
}
