package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type cisSubheadNeighbor struct {
	layout, block, index int
	box                  pciBox
	kind                 cisBlockKind
}

type cisFieldSubhead struct {
	owner, field        int
	page, layout, block int
	before, after       int
	box                 pciBox
	words               int
	wordSHA             string
	previous, next      cisSubheadNeighbor
}

func cisInvalidSubhead() error { return fmt.Errorf("invalid benchmark field subhead") }

func cisBoxEdges(b pciBox) []float64 { return []float64{b.xmin, b.ymin, b.xmax, b.ymax} }

func cisFiniteBox(b pciBox) bool {
	return !slices.ContainsFunc(cisBoxEdges(b), func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) })
}

func cisWordBoxHash(words []cisWord) (string, bool) {
	sum := sha256.New()
	for _, w := range words {
		if !cisFiniteBox(w.pciBox) {
			return "", false
		}
		for _, edge := range cisBoxEdges(w.pciBox) {
			var buf [8]byte
			binary.BigEndian.PutUint64(buf[:], math.Float64bits(edge))
			_, _ = sum.Write(buf[:])
		}
	}
	return hex.EncodeToString(sum.Sum(nil)), true
}

func (e cisFieldSubhead) valid() bool {
	return e.owner >= 0 && e.field > 0 && e.field < cisFieldCount-1 && e.page > 0 && e.layout >= 0 && e.block >= 0 && e.before >= 0 && e.after >= 0 &&
		e.words >= 2 && cisPinnedDigest(e.wordSHA) && cisFiniteBox(e.box) && cisFiniteBox(e.previous.box) && cisFiniteBox(e.next.box)
}

func (f cisText) validateSubheads() error {
	for i, e := range f.subheads {
		if f.usesComputeHeadings() || !e.valid() {
			return cisInvalidSubhead()
		}
		if i == 0 {
			continue
		}
		last := f.subheads[i-1]
		if e.owner < last.owner || e.page < last.page || e.page == last.page && e.layout <= last.layout {
			return cisInvalidSubhead()
		}
	}
	return nil
}

func (e cisFieldSubhead) matches(l cisLine, m cisMain, f *cisText) bool {
	if !cisComputeIsolated(l, e.block, e.box) || len(l.words) != e.words || l.layout.blanks != e.before || !cisAzureTokens(l) {
		return false
	}
	if m.left.position(l, cisLeft) != cisInside || f.proseHeight.position(l, cisHeight) != cisAfter || f.codeHeight.position(l, cisHeight) != cisAfter {
		return false
	}
	first, _ := utf8.DecodeRuneInString(l.words[0].Text)
	if unicode.IsNumber(first) || strings.HasSuffix(l.text, "(Manual)") || strings.HasSuffix(l.text, "(Automated)") || strings.HasSuffix(l.text, ":") || cisListItem(l.text) {
		return false
	}
	sum, ok := cisWordBoxHash(l.words)
	return ok && sum == e.wordSHA
}

func (f *cisText) subheadStyle(l cisLine, m cisMain) (cisStyle, bool, error) {
	if f == nil || l.layout == nil {
		return cisStyle{}, false, nil
	}
	for i, e := range f.subheads {
		if l.page != e.page || l.layout.physical != e.layout {
			continue
		}
		if !e.matches(l, m, f) {
			return cisStyle{}, false, cisInvalidSubhead()
		}
		return cisStyle{kind: cisProse, fieldSubhead: i + 1}, true, nil
	}
	return cisStyle{}, false, nil
}

func (n cisSubheadNeighbor) matches(l cisLine, page int) bool {
	return l.page == page && l.layout != nil && n == cisSubheadNeighbor{l.layout.physical, l.block, l.index, l.pciBox, l.kind}
}

func (e cisFieldSubhead) placed(h cisBodyHeading, owner, at int) bool {
	if !h.Profile || owner != e.owner || at == 0 || at+1 >= len(h.lines) || h.lines[at].kind != cisProse {
		return false
	}
	open := ""
	for _, l := range h.lines[:at] {
		if l.kind == cisLabel {
			open = l.label
		}
	}
	previous, next := h.lines[at-1], h.lines[at+1]
	return open == cisFields()[e.field].label && e.previous.matches(previous, e.page) && e.next.matches(next, e.page) && next.layout.blanks == e.after
}

func (f cisText) checkSubheads(headings []cisBodyHeading, rows []cisChecklistRow) error {
	consumed := 0
	for owner, h := range headings {
		for at, l := range h.lines {
			if l.style.fieldSubhead == 0 {
				continue
			}
			if l.style.fieldSubhead != consumed+1 || !f.subheads[consumed].placed(h, owner, at) ||
				slices.ContainsFunc(rows, func(r cisChecklistRow) bool { return cisComputeTitle(r.Title) == cisComputeTitle(l.text) }) {
				return cisInvalidSubhead()
			}
			consumed++
		}
	}
	if consumed != len(f.subheads) {
		return cisInvalidSubhead()
	}
	return nil
}
