package parse

import (
	"math"
	"strings"
	"unicode/utf8"
)

type cisSmallGrid struct {
	pitch   float64
	origins [3]cisGridOrigin
}

type cisResidual struct{ min, max float64 }

func (b cisResidual) has(v float64) bool { return b.min <= v && v <= b.max }

type cisGridOrigin struct {
	x           float64
	left, width cisResidual
}

type cisGridWord struct{ column, offset int }

type cisGridLine struct {
	origin int
	words  []cisGridWord
}

func (g cisSmallGrid) valid() bool {
	if !(g.pitch > 0 && g.pitch < math.Inf(1)) {
		return false
	}
	found := false
	for i, o := range g.origins {
		if o == (cisGridOrigin{}) {
			continue
		}
		if !(o.x > 0 && o.x < math.Inf(1)) {
			return false
		}
		for _, b := range [...]cisResidual{o.left, o.width} {
			if !(b.min <= b.max && b.min > -g.pitch/2 && b.max < g.pitch/2) {
				return false
			}
		}
		for _, other := range g.origins[:i] {
			if other == (cisGridOrigin{}) {
				continue
			}
			delta := float64(o.x - other.x)
			lo := float64(delta + float64(o.left.min-other.left.max))
			hi := float64(delta + float64(o.left.max-other.left.min))
			if delta == 0 || !g.disjoint(lo, hi) {
				return false
			}
		}
		found = true
	}
	return found
}

func (g cisSmallGrid) disjoint(lo, hi float64) bool {
	qLo, qHi := float64(lo/g.pitch), float64(hi/g.pitch)
	if math.Abs(qLo) >= 1<<53 || math.Abs(qHi) >= 1<<53 {
		return false
	}
	k := math.Floor(qLo)
	for float64(k*g.pitch) >= lo {
		k = math.Floor(math.Nextafter(k, math.Inf(-1)))
	}
	for float64(k*g.pitch) < lo {
		k = math.Ceil(math.Nextafter(k, math.Inf(1)))
	}
	multiple := float64(k * g.pitch)
	return !math.IsInf(multiple, 0) && multiple > hi
}

func (o cisGridOrigin) accept(left, width float64) bool {
	return o.left.has(left) && o.width.has(width)
}

func (o cisGridOrigin) residuals(w cisWord, pitch, correction float64, mixed bool) (float64, float64, float64) {
	u := float64(float64(w.xmin-o.x) - correction)
	column := math.Round(u / pitch)
	left := float64(u - float64(column*pitch))
	expected := float64(float64(utf8.RuneCountInString(w.Text)) * pitch)
	if mixed {
		expected = float64(float64(11*pitch) + 18)
	}
	return column, left, float64(float64(w.xmax-w.xmin) - expected)
}

func (g cisSmallGrid) match(line cisLine, aws bool) (*cisGridLine, bool) {
	if len(line.words) == 0 || line.layout == nil || line.layout.second != nil || strings.HasSuffix(line.layout.raw, " ") {
		return nil, false
	}
	mixed := aws && cisAWSGridPosition(line)
	if mixed && !cisAWSGridEvidence(line) {
		return nil, false
	}
	columns := [...]int{0, 14, 17, 22, 29, 36, 43}
	out := cisGridLine{origin: -1, words: make([]cisGridWord, len(line.words))}
	raw, offset := line.layout.raw, 0
	for i, w := range line.words {
		mixedWord := mixed && i == 0
		if aws && !mixedWord && strings.ContainsRune(w.Text, '、') {
			return nil, false
		}
		rest := strings.TrimLeft(raw, " ")
		offset += len(raw) - len(rest)
		word, tail, space := strings.Cut(rest, " ")
		if word == "" || word != w.Text || space != (i+1 < len(line.words)) {
			return nil, false
		}
		correction := 0.0
		if mixed && i > 0 {
			correction = float64(2 * float64(9-g.pitch))
		}
		origin := -1
		for index, o := range g.origins {
			if o == (cisGridOrigin{}) {
				continue
			}
			c, left, width := o.residuals(w, g.pitch, correction, mixedWord)
			if !(c >= 0 && c <= math.MaxUint32 && o.accept(left, width)) {
				continue
			}
			if origin >= 0 || mixed && (index != 1 || c != float64(columns[i])) {
				return nil, false
			}
			origin = index
			out.words[i] = cisGridWord{int(c), offset}
		}
		if origin < 0 || i > 0 && origin != out.origin {
			return nil, false
		}
		out.origin = origin
		offset += utf8.RuneCountInString(word) + 1
		raw = tail
	}
	return &out, true
}
