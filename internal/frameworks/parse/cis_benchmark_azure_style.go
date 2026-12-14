package parse

import (
	"fmt"
	"strings"
)

type cisFragment struct{ block, index, count, words int }
type cisAzureBands struct {
	prose          cisBandSet
	marker, large  cisBand
	gapMin, gapMax float64
}

func (f cisText) azureWords() bool { return f.azure || f.aiml || f.usesComputeHeadings() }

func cisAzureTokens(l cisLine) bool {
	if l.layout == nil || l.layout.second != nil {
		return false
	}
	i := 0
	for t := range strings.SplitSeq(l.layout.raw, " ") {
		if t == "" {
			continue
		}
		if i == len(l.words) || l.words[i].Text != t {
			return false
		}
		i++
	}
	return i == len(l.words)
}

func (f cisText) azureMarker(l cisLine) (bool, bool) {
	if len(l.words) < 2 || l.words[0].Text != "•" || !cisAzureTokens(l) {
		return false, false
	}
	raw := strings.TrimLeft(l.layout.raw, " ")
	rest := strings.TrimPrefix(raw, "•")
	spaces := len(rest) - len(strings.TrimLeft(rest, " "))
	if f.aiml {
		index := l.layout.physical - 10
		if l.page != 339 || index < 0 || index > 4 {
			return false, spaces == 1 && len(l.fragments) == 1 && !l.joined && l.fragments[0].words == len(l.words)
		}
		if len(l.layout.raw)-len(raw) != 4 || spaces != 4 || !l.joined || len(l.fragments) != 2 {
			return false, false
		}
		a, b := l.fragments[0], l.fragments[1]
		return true, a.block == 7 && b.block == 8 && a.index == index && b.index == index && a.words == 1 && b.words == len(l.words)-1
	}
	if spaces != 1 && spaces != 3 {
		return false, false
	}
	switch len(l.fragments) {
	case 1:
		return false, spaces == 1 && !l.joined && l.fragments[0].words == len(l.words)
	case 2:
		a, b := l.fragments[0], l.fragments[1]
		return spaces == 3, l.joined && a.block != b.block && a.words == 1 && b.words == len(l.words)-1
	}
	return false, false
}

func (f cisText) azureStyle(l cisLine, m cisMain) (cisStyle, error) {
	invalid := func() (cisStyle, error) { return cisStyle{}, fmt.Errorf("invalid benchmark word style") }
	if len(l.words) == 0 || l.layout == nil {
		return invalid()
	}
	s := cisStyle{kind: cisProse}
	large, small, heading := 0, 0, 0
	bands := m.heights.active()
	if f.usesComputeHeadings() {
		bands = f.headingScan()
	}
	lastProse := -1
	for i, w := range l.words {
		h := w.ymax - w.ymin
		leadingBullet := f.usesComputeHeadings() && i == 0 && strings.HasPrefix(strings.TrimLeft(l.layout.raw, " "), "•")
		if (w.Text == "•" || leadingBullet) && !f.azureBands.marker.has(h) {
			return invalid()
		}
		switch {
		case f.azureBands.marker.has(h):
			if i != 0 {
				return invalid()
			}
			if f.storage {
				indent := len(l.layout.raw) - len(strings.TrimLeft(l.layout.raw, " "))
				if indent < 3 || indent > 5 || len(l.fragments) != 1 {
					return invalid()
				}
			}
			s.wide, s.marker = f.azureMarker(l)
			if !s.marker || f.usesComputeHeadings() && s.wide != l.joined {
				return invalid()
			}
		case f.azureBands.large.has(h):
			large++
		case f.codeHeight.has(h):
			small++
		case f.proseHeight.has(h), f.azureBands.prose.slots[0].has(h), f.azureBands.prose.slots[1].has(h):
			lastProse = i
		default:
			found := false
			for j, b := range bands {
				if b.has(h) {
					if heading > 0 && s.heading != j {
						return invalid()
					}
					s.heading = j
					heading++
					found = true
					break
				}
			}
			if !found {
				return invalid()
			}
		}
	}
	n := len(l.words)
	s.proportional = lastProse >= 0
	if s.proportional && len(l.fragments) > 0 {
		last := l.fragments[len(l.fragments)-1]
		if f.aiml {
			s.anchor = lastProse >= n-last.words
		} else {
			s.anchor = s.marker || l.block == last.block
		}
	}
	if _, ok := cisAzureAt(l); f.azure && ok {
		if large != n {
			return invalid()
		}
		s.kind, s.isolated = cisLiteral, true
		return s, nil
	}
	switch {
	case heading == n:
		s.kind = cisHeading
	case small == n:
		if f.storage && (l.joined || len(l.fragments) != 1) {
			return invalid()
		}
		s.kind = cisLiteral
	case heading > 0 || small > 0:
		return invalid()
	default:
		if !s.marker {
			left := m.labelLeft.position(l, cisLeft) == cisInside
			for j, width := range m.labelWidths.active() {
				matches := left && width.position(l, cisWidth) == cisInside
				if f.aiml && l.text == cisFields()[j].label {
					s.label = matches && m.labelHeight.position(l, cisHeight) == cisInside
					s.labelConflict = !s.label
					break
				}
				if !matches {
					continue
				}
				height := m.labelHeight.position(l, cisHeight)
				s.labelConflict = f.aiml || height == cisStraddles || large > 0 && s.proportional
				s.label = height == cisInside && !f.aiml
				break
			}
		}
		s.wrap = large == n
		s.inline = large > 0 && !s.wrap
		s.header = !s.marker && large == 0 && f.mapping.headerHeight.position(l, cisHeight) == cisInside
	}
	return s, nil
}

func (a cisAzureBands) validPage(lines []cisLine, m cisMain) bool {
	anchored := false
	var last cisFragment
	for i, l := range lines {
		if l.kind != cisProse {
			anchored = false
			continue
		}
		if len(l.fragments) == 0 || l.layout == nil {
			return false
		}
		if l.style.wrap {
			if !anchored || i == 0 || l.joined || len(l.fragments) != 1 || l.layout.blanks != 0 || l.list {
				return false
			}
			prev := lines[i-1]
			gap := l.ymin - prev.ymax
			first := l.fragments[0]
			if l.page != prev.page || l.block != first.block || first.block != last.block || first.index != last.index+1 || l.layout.physical != prev.layout.physical+1 || !(gap >= a.gapMin && gap <= a.gapMax && gap <= m.paragraphGap) {
				return false
			}
		} else {
			anchored = l.style.anchor
		}
		last = l.fragments[len(l.fragments)-1]
	}
	return true
}
