package parse

import (
	"cmp"
	"math"
	"slices"
)

func cisDisjoint(ordered bool, bands ...cisBand) bool {
	if !ordered && len(bands) > 1 {
		bands = slices.Clone(bands)
		slices.SortFunc(bands, func(a, b cisBand) int { return cmp.Compare(a.min, b.min) })
	}
	for i, b := range bands {
		if !(b.min >= 0 && b.min <= b.max && b.max > 0 && b.max < math.Inf(1)) || i > 0 && bands[i-1].max >= b.min {
			return false
		}
	}
	return true
}

type cisDimension uint8

const (
	cisHorizontal cisDimension = iota
	cisVertical
	cisTop
	cisHeight
	cisLeft
	cisWidth
)

type cisPosition uint8

const (
	cisStraddles cisPosition = iota
	cisBefore
	cisInside
	cisAfter
)

func (b cisBand) position(l cisLine, dimension cisDimension) cisPosition {
	if len(l.words) == 0 || b.min > b.max {
		return cisStraddles
	}
	var position cisPosition
	for i, w := range l.words {
		low, high := w.ymin, w.ymax
		switch dimension {
		case cisHorizontal:
			low, high = w.xmin, w.xmax
		case cisVertical:
		case cisTop:
			high = low
		case cisHeight:
			low = w.ymax - w.ymin
			high = low
		case cisLeft:
			low = l.words[0].xmin
			high = low
		case cisWidth:
			low = l.words[len(l.words)-1].xmax - l.words[0].xmin
			high = low
		default:
			return cisStraddles
		}
		var current cisPosition
		switch {
		case high < b.min:
			current = cisBefore
		case low > b.max:
			current = cisAfter
		case b.contains(low, high):
			current = cisInside
		default:
			return cisStraddles
		}
		if i > 0 && position != current {
			return cisStraddles
		}
		position = current
	}
	return position
}
