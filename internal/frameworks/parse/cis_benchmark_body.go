package parse

import (
	"fmt"
	"strings"
)

type cisMain struct {
	firstTop, top, left    cisBand
	heights                cisBandSet
	labelLeft, labelHeight cisBand
	labelWidths            cisBandSet
	wrapGap, paragraphGap  float64
}

type cisPageDecision struct {
	opening      *cisBodyHeading
	openingLines int
}

func cisNewBlockState(f *cisText) cisBlockState {
	state := cisBlockState{regions: make(map[int][]cisTableBand)}
	if f != nil {
		for _, band := range f.tables.active() {
			bands := state.regions[band.page]
			state.regions[band.page] = append(bands, band)
		}
	}
	return state
}

func cisWalkPrepared(g cisGeometry, m cisMain, f *cisText, pages [][]cisLine) ([]cisBodyHeading, error) {
	var headings []cisBodyHeading
	var witnesses []cisComputeWitness
	if f != nil && f.compute {
		witnesses = cisComputeWitnesses()
	}
	consumed := 0
	state := cisNewBlockState(f)
	for i, aligned := range pages {
		if len(aligned) == 1 && aligned[0].exclusion == cisAzureFurniture && f != nil && f.azure && aligned[0].page == 109 {
			continue
		}
		lines := aligned
		top := m.top
		if i == 0 {
			if !g.opener(lines[0], "Recommendations") {
				return nil, fmt.Errorf("missing benchmark recommendations")
			}
			top = m.firstTop
			lines = lines[1:]
		}
		if len(lines) == 0 {
			return nil, fmt.Errorf("missing benchmark body content")
		}
		if lines[0].layout != nil && lines[0].layout.decision != nil {
			decided := lines[0].layout.decision
			state.opening, state.openingLines = decided.opening, decided.openingLines
			state.regions = nil
		} else if err := state.ownBlocks(lines, m, f, top); err != nil {
			return nil, err
		}
		if state.opening != nil {
			headings = append(headings, *state.opening)
			lines = lines[state.openingLines:]
		}
		if len(headings) == 0 {
			return nil, fmt.Errorf("orphan benchmark continuation")
		}
		h := &headings[len(headings)-1]
		for _, l := range aligned[:len(aligned)-len(lines)] {
			h.starts = append(h.starts, l.layout.starts...)
		}
		for j, l := range lines {
			if l.style.computeWitness != 0 {
				if consumed >= len(witnesses) || l.style.computeWitness != consumed+1 {
					return nil, fmt.Errorf("unexpected benchmark heading evidence")
				}
				opening, err := witnesses[consumed].consume(lines, j, h, m)
				if err != nil {
					return nil, err
				}
				consumed++
				if opening != nil {
					headings = append(headings, *opening)
					h = &headings[len(headings)-1]
					h.starts = append(h.starts, l.layout.starts...)
					continue
				}
			}
			h.starts = append(h.starts, l.layout.starts...)
			if l.kind == cisHeading || g.opener(l, "Recommendations") {
				return nil, fmt.Errorf("unexpected benchmark heading")
			}
			if l.kind == cisLabel && h.Assessment == "" {
				return nil, fmt.Errorf("orphan benchmark label")
			}
			if l.kind == cisLabel && l.label == "Profile Applicability:" {
				if len(h.lines) != 0 || h.Assessment == "" {
					return nil, fmt.Errorf("unexpected benchmark profile")
				}
				h.Profile = true
			}
			h.lines = append(h.lines, l)
		}
	}
	if err := state.finishMapping(f); err != nil {
		return nil, err
	}
	if consumed != len(witnesses) || len(headings) == 0 || len(state.regions) != 0 || state.previous != nil {
		return nil, fmt.Errorf("incomplete benchmark body")
	}
	for i := range headings {
		h := &headings[i]
		if h.Assessment != "" && !h.Profile {
			return nil, fmt.Errorf("missing benchmark profile")
		}
		if h.Assessment == "" && f == nil {
			body, err := (cisText{}).text(h.lines, m)
			h.Body = body
			if err != nil {
				return nil, err
			}
		}
	}
	return headings, nil
}

func cisAfterHeading(l, last cisLine) bool {
	return l.block != last.block && l.ymin >= last.ymax
}

func (m cisMain) heading(lines []cisLine, top cisBand) (cisBodyHeading, int, error) {
	first := lines[0]
	if first.kind != cisHeading || first.index != 0 || top.position(first, cisTop) != cisInside || m.left.position(first, cisLeft) != cisInside || !cisCitation(first.words[0].Text) {
		return cisBodyHeading{}, 0, fmt.Errorf("invalid benchmark heading")
	}
	h := cisBodyHeading{ID: first.words[0].Text, Page: first.page}
	n := 1
	for n < len(lines) && lines[n].kind == cisHeading && lines[n].block == first.block && lines[n].style.heading == first.style.heading {
		l := lines[n]
		if l.index != n || m.left.position(l, cisLeft) != cisInside || l.ymin < lines[n-1].ymax || l.ymin-lines[n-1].ymax > m.wrapGap {
			return cisBodyHeading{}, 0, fmt.Errorf("invalid benchmark heading wrap")
		}
		n++
	}
	for _, l := range lines[n:] {
		if !cisAfterHeading(l, lines[n-1]) {
			return cisBodyHeading{}, 0, fmt.Errorf("ambiguous benchmark heading boundary")
		}
	}
	var title []string
	for i, l := range lines[:n] {
		for j, w := range l.words {
			if i == 0 && j == 0 {
				continue
			}
			if w.Text == "(Manual)" || w.Text == "(Automated)" {
				if i != n-1 || j != len(l.words)-1 {
					return cisBodyHeading{}, 0, fmt.Errorf("nonterminal benchmark assessment")
				}
				h.Assessment = cisAssessment(w.Text[1 : len(w.Text)-1])
			} else {
				title = append(title, w.Text)
			}
		}
	}
	h.Title = strings.Join(title, " ")
	if n == 2 && len(first.words) > 1 && strings.HasSuffix(first.text, "-") {
		h.hyphenWrap = len(first.text) - len(h.ID) - 1
	}
	if h.Title == "" || strings.Contains(h.Title, "(Manual)") || strings.Contains(h.Title, "(Automated)") {
		return cisBodyHeading{}, 0, fmt.Errorf("invalid benchmark heading title")
	}
	return h, n, nil
}

func (m cisMain) separator(prev, l cisLine) string {
	if l.list {
		return "\n"
	}
	if l.style.wrap {
		return " "
	}
	if l.page == prev.page && (l.block != prev.block || l.ymin-prev.ymax > m.paragraphGap) {
		return "\n\n"
	}
	return " "
}
