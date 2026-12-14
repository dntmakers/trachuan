package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"unicode/utf8"
)

type cisAzureLiteral struct{ page, physical, block, words, indent, before, after int }
type cisAzureGrid struct{ pitch, origin, left, width, tail float64 }

func cisAzureAt(l cisLine) (cisAzureLiteral, bool) {
	for _, w := range cisAzureLiterals() {
		if l.page == w.page && l.layout.physical == w.physical {
			return w, true
		}
	}
	return cisAzureLiteral{}, false
}

func (g cisAzureGrid) accept(left, width float64) bool {
	return math.Abs(left) <= g.left && math.Abs(width) <= g.width
}

func (g cisAzureGrid) check(l cisLine, indent int) bool {
	if !(g.pitch > 0 && g.pitch < math.Inf(1) && g.left >= 0 && g.width >= 0 && max(g.left, g.width) < g.pitch/2 && g.width < g.tail) || !cisAzureTokens(l) || len(l.words) == 0 {
		return false
	}
	raw := l.layout.raw
	if len(raw)-len(strings.TrimLeft(raw, " ")) != indent {
		return false
	}
	col := -indent
	for _, w := range l.words {
		rest := strings.TrimLeft(raw, " ")
		col += len(raw) - len(rest)
		n := utf8.RuneCountInString(w.Text)
		x := w.xmin - g.origin
		if col < 0 || math.Round(x/g.pitch) != float64(col) || !g.accept(math.FMA(-float64(col), g.pitch, x), math.FMA(-float64(n), g.pitch, w.xmax-w.xmin)) {
			return false
		}
		col += n
		raw = rest[len(w.Text):]
	}
	return true
}

func (g cisAzureGrid) validLine(l cisLine) bool {
	w, ok := cisAzureAt(l)
	return ok && g.check(l, w.indent)
}

func (w cisAzureLiteral) matches(lines []cisLine, i int) bool {
	if i == 0 || i+1 >= len(lines) || lines[i-1].block == lines[i+1].block {
		return false
	}
	l := lines[i]
	if l.kind != cisLiteral || l.page != w.page || l.layout.physical != w.physical || l.block != w.block || l.index != 0 || l.joined || len(l.fragments) != 1 || l.fragments[0] != (cisFragment{w.block, 0, 1, w.words}) || len(l.words) != w.words || len(l.layout.raw)-len(strings.TrimLeft(l.layout.raw, " ")) != w.indent || l.layout.blanks != w.before || lines[i+1].layout.blanks != w.after {
		return false
	}
	for _, j := range []int{i - 1, i + 1} {
		other := lines[j]
		if other.page != w.page || other.kind != cisProse || other.block == w.block {
			return false
		}
		for _, part := range other.fragments {
			if part.block == w.block {
				return false
			}
		}
	}
	return true
}

func cisAzureInventory(pages [][]cisLine, all, wider string, expected []cisAzureLiteral) bool {
	markers, wide := sha256.New(), sha256.New()
	next := 0
	for _, lines := range pages {
		for i, l := range lines {
			if l.style.marker {
				if l.kind != cisProse || !l.list || l.page <= 0 || l.layout.physical < 0 {
					return false
				}
				var pair [8]byte
				binary.BigEndian.PutUint32(pair[:4], uint32(l.page))
				binary.BigEndian.PutUint32(pair[4:], uint32(l.layout.physical))
				markers.Write(pair[:])
				if l.style.wide {
					wide.Write(pair[:])
				}
			}
			if l.style.isolated {
				if next >= len(expected) || !expected[next].matches(lines, i) {
					return false
				}
				next++
			}
		}
	}
	return next == len(expected) && hex.EncodeToString(markers.Sum(nil)) == all && hex.EncodeToString(wide.Sum(nil)) == wider
}
