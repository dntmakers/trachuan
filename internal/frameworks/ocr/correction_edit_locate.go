package ocr

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type correctionNormalized struct {
	text         string
	starts, ends []int
}

func correctionLocate(text string, page correctionNormalized, f checkFinding, e correctionEdit, findingCount int) (int, int, bool) {
	if text == "" {
		return 0, 0, f.Kind == "missing_text" && findingCount == 1 && e.AnchorSide == "none" && e.Anchor == ""
	}
	haystack, needle := page.text, strings.Join(strings.Fields(f.OCR), " ")
	if f.Kind == "missing_text" {
		haystack, needle = text, e.Anchor
	}
	if needle == "" {
		return 0, 0, false
	}
	var anchorOffsets []bool
	if f.Kind != "missing_text" && e.AnchorSide != "none" {
		anchorOffsets = make([]bool, len(text)+1)
		correctionSearch(text, e.Anchor, func(i int) bool {
			if e.AnchorSide == "before" {
				i += len(e.Anchor)
			}
			anchorOffsets[i] = true
			return true
		})
	}
	count, start, end := 0, 0, 0
	correctionSearch(haystack, needle, func(i int) bool {
		a, b := i, i+len(needle)
		if f.Kind == "missing_text" {
			if e.AnchorSide == "before" {
				a = b
			} else {
				b = a
			}
		} else {
			a, b = page.starts[a], page.ends[b-1]
		}
		if !correctionBoundary(text, a) || !correctionBoundary(text, b) {
			return true
		}
		if f.Kind != "missing_text" {
			if e.AnchorSide == "before" && !anchorOffsets[a] {
				return true
			}
			if e.AnchorSide == "after" && !anchorOffsets[b] {
				return true
			}
		}
		count++
		start, end = a, b
		return count < 2
	})
	if count != 1 || text[start:end] != e.Before {
		return 0, 0, false
	}
	return start, end, true
}

func correctionSearch(text, pattern string, visit func(int) bool) {
	prefix := make([]int, len(pattern))
	for i, j := 1, 0; i < len(pattern); i++ {
		for j > 0 && pattern[i] != pattern[j] {
			j = prefix[j-1]
		}
		if pattern[i] == pattern[j] {
			j++
		}
		prefix[i] = j
	}
	for i, j := 0, 0; i < len(text); i++ {
		for j > 0 && text[i] != pattern[j] {
			j = prefix[j-1]
		}
		if text[i] == pattern[j] {
			j++
		}
		if j == len(pattern) {
			if !visit(i + 1 - j) {
				return
			}
			j = prefix[j-1]
		}
	}
}
func correctionBoundary(s string, p int) bool {
	return p >= 0 && p <= len(s) && (p == len(s) || utf8.RuneStart(s[p]))
}
func correctionNormalize(s string) correctionNormalized {
	var b strings.Builder
	var starts, ends []int
	pendingStart, pendingEnd := -1, -1
	for i, r := range s {
		n := utf8.RuneLen(r)
		if unicode.IsSpace(r) {
			if b.Len() > 0 {
				if pendingStart < 0 {
					pendingStart = i
				}
				pendingEnd = i + n
			}
			continue
		}
		if pendingStart >= 0 {
			b.WriteByte(' ')
			starts = append(starts, pendingStart)
			ends = append(ends, pendingEnd)
			pendingStart = -1
		}
		b.WriteString(s[i : i+n])
		for j := 0; j < n; j++ {
			starts = append(starts, i+j)
			ends = append(ends, i+j+1)
		}
	}
	return correctionNormalized{b.String(), starts, ends}
}
