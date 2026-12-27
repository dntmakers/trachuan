package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strings"
)

type cisLabelLines struct {
	before, after float64
	sha           string
}

func (p cisLabelLines) validate() error {
	floor := func(v float64) bool { return v >= 0 && v < math.Inf(1) }
	if !floor(p.before) || !floor(p.after) || p.sha != "" && !cisPinnedDigest(p.sha) {
		return fmt.Errorf("invalid benchmark label inventory")
	}
	return nil
}

func (p cisLabelLines) spaced(lines []cisLine, at int) bool {
	l := &lines[at]
	if at > 0 && lines[at-1].page == l.page && l.ymin-lines[at-1].ymax < p.before {
		return false
	}
	return at+1 == len(lines) || lines[at+1].page != l.page || lines[at+1].ymin-l.ymax >= p.after
}

func (m cisMain) labelLine(l *cisLine) bool {
	return l.kind == cisProse && !l.list && strings.HasSuffix(l.text, ":") &&
		!slices.ContainsFunc(l.fragments, func(f cisFragment) bool { return f.count != 1 }) &&
		m.labelLeft.position(*l, cisLeft) == cisInside && m.labelHeight.position(*l, cisHeight) == cisInside
}

func (p cisLabelLines) inventory(headings []cisBodyHeading, m cisMain) bool {
	sum := sha256.New()
	found := false
	for ordinal, h := range headings {
		if !h.Profile {
			continue
		}
		field := -1
		for i := range h.lines {
			l := &h.lines[i]
			if l.kind == cisLabel {
				field = cisFieldIndex(l.label)
				if !p.spaced(h.lines, i) {
					return false
				}
				continue
			}
			if !m.labelLine(l) || !p.spaced(h.lines, i) {
				continue
			}
			found = true
			var buf [20]byte
			for k, v := range [...]int{ordinal, field, l.page, l.layout.physical, l.block} {
				if v < 0 || uint64(v) > math.MaxUint32 {
					return false
				}
				binary.BigEndian.PutUint32(buf[k*4:], uint32(v))
			}
			_, _ = sum.Write(buf[:])
		}
	}
	if !found {
		return p.sha == ""
	}
	return hex.EncodeToString(sum.Sum(nil)) == p.sha
}

func cisFieldIndex(label string) int {
	fields := cisFields()
	return slices.IndexFunc(fields[:], func(f cisField) bool { return f.label == label })
}

type cisListText struct {
	page   int
	blocks []int
}

func (t *cisListText) misplaced(l *cisLine) bool {
	if l.page != t.page {
		t.page, t.blocks = l.page, t.blocks[:0]
	}
	if l.kind != cisProse {
		return false
	}
	if l.list {
		text := l.fragments
		if len(text) > 1 && text[0].words == 1 {
			text = text[1:]
		}
		for _, f := range text {
			t.blocks = append(t.blocks, f.block)
		}
		return false
	}
	return cisFieldIndex(l.text) >= 0 && slices.ContainsFunc(l.fragments, func(f cisFragment) bool { return !slices.Contains(t.blocks, f.block) })
}
