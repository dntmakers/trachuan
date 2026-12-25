package ocr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type correctionEdit struct {
	Page          int    `json:"page"`
	FindingSHA256 string `json:"finding_sha256"`
	Before        string `json:"before"`
	After         string `json:"after"`
	AnchorSide    string `json:"anchor_side"`
	Anchor        string `json:"anchor"`
}

type correctionEditRow struct {
	Page          int    `json:"page"`
	FindingSHA256 string `json:"finding_sha256"`
	Start         int    `json:"start"`
	End           int    `json:"end"`
	Replacement   string `json:"replacement"`
}

type correctionResolved struct {
	row            correctionEditRow
	prefix, suffix bool
	outputStart    int
}

func proveCorrectionEdits(pages []bundlePage, findings []checkFinding, edits []correctionEdit) ([]correctionEditRow, []bundlePage, string, error) {
	return proveCorrectionEditsMode(pages, findings, edits, true)
}

func proveCorrectionEditsMode(pages []bundlePage, findings []checkFinding, edits []correctionEdit, requireReading bool) ([]correctionEditRow, []bundlePage, string, error) {
	fail := func() ([]correctionEditRow, []bundlePage, string, error) {
		return nil, nil, "", errors.New("invalid correction edits")
	}
	if len(pages) == 0 || len(pages) > maxPages || len(edits) == 0 || len(edits) > 1024 {
		return fail()
	}
	for i, p := range pages {
		if p.Page != i+1 || !validPageText(p.Text) || !validHex(p.ImageSHA256, 64) {
			return fail()
		}
	}
	byDigest := make(map[string]checkFinding, len(findings))
	counts := make([]int, len(pages))
	for _, f := range findings {
		d, err := findingDigest(f)
		if err != nil || f.Page < 1 || f.Page > len(pages) {
			return fail()
		}
		if _, exists := byDigest[d]; exists {
			return fail()
		}
		byDigest[d] = f
		counts[f.Page-1]++
	}
	seen := map[string]bool{}
	pageCounts := make([]int, len(pages))
	resolved := make([]correctionResolved, 0, len(edits))
	ordered := append([]correctionEdit(nil), edits...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Page < ordered[j].Page })
	var normalized correctionNormalized
	normalizedPage := 0
	rowBytes := 0
	for _, e := range ordered {
		f, ok := byDigest[e.FindingSHA256]
		if !ok || seen[e.FindingSHA256] || e.Page != f.Page {
			return fail()
		}
		seen[e.FindingSHA256] = true
		pageCounts[e.Page-1]++
		if pageCounts[e.Page-1] > 64 {
			return fail()
		}
		for _, s := range []string{e.Before, e.After, e.Anchor} {
			if len(s) > 4096 || !validCheckString(s) {
				return fail()
			}
		}
		if e.AnchorSide != "none" && e.AnchorSide != "before" && e.AnchorSide != "after" {
			return fail()
		}
		if (e.AnchorSide == "none") != (e.Anchor == "") {
			return fail()
		}
		prefix, suffix, ok := correctionReplacement(f, e)
		if !ok {
			return fail()
		}
		text := pages[e.Page-1].Text
		var page correctionNormalized
		if f.Kind != "missing_text" && text != "" {
			if strings.Join(strings.Fields(f.OCR), " ") != strings.Join(strings.Fields(e.Before), " ") {
				return fail()
			}
			if normalizedPage != e.Page {
				normalized = correctionNormalize(text)
				normalizedPage = e.Page
			}
			page = normalized
		}
		start, end, ok := correctionLocate(text, page, f, e, counts[e.Page-1])
		if !ok || e.Before == e.After {
			return fail()
		}
		row := correctionEditRow{e.Page, e.FindingSHA256, start, end, e.After}
		data, err := json.Marshal(row)
		if err != nil || len(data)+1 > maxCorrectionEditBytes-rowBytes {
			return fail()
		}
		rowBytes += len(data) + 1
		resolved = append(resolved, correctionResolved{row: row, prefix: prefix, suffix: suffix})
	}
	sort.Slice(resolved, func(i, j int) bool {
		a, b := resolved[i].row, resolved[j].row
		if a.Page != b.Page {
			return a.Page < b.Page
		}
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.End < b.End
	})
	pageSizes := make([]int, len(pages))
	for i := 0; i < len(resolved); {
		page := resolved[i].row.Page
		size, pos, j := len(pages[page-1].Text), 0, i
		for j < len(resolved) && resolved[j].row.Page == page {
			r := resolved[j].row
			if r.Start < pos || (j > i && r.Start == r.End && resolved[j-1].row.Start == r.Start && resolved[j-1].row.End == r.End) {
				return fail()
			}
			size += len(r.Replacement) - (r.End - r.Start)
			pos = r.End
			j++
		}
		if size < 0 || size > maxPageTextBytes {
			return fail()
		}
		pageSizes[page-1] = size
		i = j
	}
	out := append([]bundlePage(nil), pages...)
	rows := make([]correctionEditRow, 0, len(resolved))
	changed := false
	for i := 0; i < len(resolved); {
		j := i
		page := resolved[i].row.Page
		text := pages[page-1].Text
		var b strings.Builder
		b.Grow(pageSizes[page-1])
		pos := 0
		for j < len(resolved) && resolved[j].row.Page == page {
			r := &resolved[j]
			b.WriteString(text[pos:r.row.Start])
			r.outputStart = b.Len()
			b.WriteString(r.row.Replacement)
			pos = r.row.End
			rows = append(rows, r.row)
			j++
		}
		b.WriteString(text[pos:])
		result := b.String()
		if !validPageText(result) {
			return fail()
		}
		out[page-1].Text = result
		changed = changed || result != text
		for k := i; k < j; k++ {
			if !correctionEdges(result, resolved[k]) {
				return fail()
			}
		}
		i = j
	}
	if !requireReading {
		return rows, out, "", nil
	}
	if !changed {
		return fail()
	}
	h := sha256.New()
	nonempty := false
	for _, page := range out {
		if hasPageReading(page.Text) {
			nonempty = true
		}
		data, err := json.Marshal(page)
		if err != nil {
			return fail()
		}
		_, _ = h.Write(data)
		_, _ = h.Write([]byte{'\n'})
	}
	if requireReading && !nonempty {
		return fail()
	}
	return rows, out, hex.EncodeToString(h.Sum(nil)), nil
}

func correctionReplacement(f checkFinding, e correctionEdit) (bool, bool, bool) {
	if f.Kind == "extra_text" {
		return false, false, e.Before != "" && e.After == "" && strings.TrimSpace(f.PDF) == ""
	}
	if f.Kind != "missing_text" {
		return false, false, e.Before != "" && strings.TrimSpace(f.OCR) != "" && strings.TrimSpace(f.PDF) != "" && e.After == f.PDF
	}
	if e.Before != "" || strings.TrimSpace(f.PDF) == "" {
		return false, false, false
	}
	extra := len(e.After) - len(f.PDF)
	if extra < 0 || extra > 2 {
		return false, false, false
	}
	for pre := 0; pre <= 1; pre++ {
		post := extra - pre
		if post < 0 || post > 1 || (pre == 1 && e.After[0] != ' ' && e.After[0] != '\n') || (post == 1 && e.After[len(e.After)-1] != ' ' && e.After[len(e.After)-1] != '\n') {
			continue
		}
		if e.After[pre:len(e.After)-post] == f.PDF {
			return pre == 1, post == 1, true
		}
	}
	return false, false, false
}

func correctionEdges(s string, r correctionResolved) bool {
	start, end := r.outputStart, r.outputStart+len(r.row.Replacement)
	quoteStart, quoteEnd := start, end
	if r.prefix {
		quoteStart++
	}
	if r.suffix {
		quoteEnd--
	}
	if r.prefix && !correctionBetween(s, start) {
		return false
	}
	if r.suffix && !correctionBetween(s, end-1) {
		return false
	}
	if quoteStart < quoteEnd {
		first, _ := utf8.DecodeRuneInString(s[quoteStart:quoteEnd])
		last, _ := utf8.DecodeLastRuneInString(s[quoteStart:quoteEnd])
		if unicode.IsSpace(first) && start > 0 {
			prev, _ := utf8.DecodeLastRuneInString(s[:start])
			if unicode.IsSpace(prev) {
				return false
			}
		}
		if unicode.IsSpace(last) && end < len(s) {
			next, _ := utf8.DecodeRuneInString(s[end:])
			if unicode.IsSpace(next) {
				return false
			}
		}
	}
	return true
}
func correctionBetween(s string, at int) bool {
	if at == 0 || at+1 >= len(s) {
		return false
	}
	a, _ := utf8.DecodeLastRuneInString(s[:at])
	b, _ := utf8.DecodeRuneInString(s[at+1:])
	return !unicode.IsSpace(a) && !unicode.IsSpace(b)
}
