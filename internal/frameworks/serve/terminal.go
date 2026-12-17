package serve

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/parse"
	"golang.org/x/text/unicode/norm"
)

type nameSpan struct {
	start, end int
	code       string
}

func nameBoundary(r rune) bool {
	return r != '_' && r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

func (e *Engine) terminalName(q string) (nameSpan, bool) {
	var matches []nameSpan
	seen := map[[2]string]bool{}
	for _, v := range e.versions {
		for _, name := range append([]string{v.info.Code}, v.aliases...) {
			name = strings.ToUpper(norm.NFC.String(name))
			key := [2]string{v.info.Code, name}
			if name == "" || seen[key] {
				continue
			}
			seen[key] = true
			for offset := 0; offset < len(q); {
				i := strings.Index(q[offset:], name)
				if i < 0 {
					break
				}
				start := offset + i
				end := start + len(name)
				offset = start + 1
				left, _ := utf8.DecodeLastRuneInString(q[:start])
				right, _ := utf8.DecodeRuneInString(q[end:])
				if nameBoundary(left) && nameBoundary(right) {
					matches = append(matches, nameSpan{start, end, v.info.Code})
				}
			}
		}
	}
	if len(matches) == 0 {
		return nameSpan{}, false
	}
	slices.SortFunc(matches, func(a, b nameSpan) int {
		if n := cmp.Compare(a.start, b.start); n != 0 {
			return n
		}
		return cmp.Compare(b.end, a.end)
	})
	first := matches[0]
	for _, m := range matches[1:] {
		if m.end > first.end || (m.start == first.start && m.end == first.end && m.code != first.code) {
			return nameSpan{}, false
		}
	}
	return first, true
}

func lookupCitation(v version, citation string, validator businesskey.Validator) (string, bool) {
	normalized := strings.ReplaceAll(citation, " ", "")
	if v.cisBenchmark {
		return normalized, parse.ValidCISBenchmarkCitation(normalized)
	}
	return normalized, validator.Valid(v.info.Code, v.info.Version, citation)
}

type terminalKey struct{ kind, norm string }

func terminalKeys(v version, suffixes []string, validator businesskey.Validator) map[terminalKey]bool {
	keys := map[terminalKey]bool{}
	for _, s := range suffixes {
		add := func(kind, raw string) {
			if citation, ok := lookupCitation(v, raw, validator); ok {
				keys[terminalKey{kind, citation}] = true
			}
		}
		add("", s)
		for i := 0; i < len(s); i++ {
			if s[i] != ' ' {
				continue
			}
			end := i
			for i+1 < len(s) && s[i+1] == ' ' {
				i++
			}
			add(s[:end], s[i+1:])
		}
	}
	return keys
}

func (e *Engine) terminalPins(query string, controls map[int64]*control) []ranked {
	q := strings.ToUpper(norm.NFC.String(query))
	name, ok := e.terminalName(q)
	if !ok || name.end == len(q) || q[name.end] != ' ' {
		return nil
	}
	suffix := strings.Trim(q[name.end:], " ")
	if suffix == "" {
		return nil
	}
	prefix := strings.Trim(q[:name.start], " ")
	if prefix != "" && strings.IndexFunc(prefix, unicode.IsLetter) < 0 {
		return nil
	}
	suffixes := []string{suffix}
	if prefix != "" && strings.ContainsAny(suffix[len(suffix)-1:], "?.!") {
		suffixes = append(suffixes, strings.TrimRight(suffix[:len(suffix)-1], " "))
	}
	byVersion := map[int64][]*control{}
	for _, c := range controls {
		byVersion[c.versionID] = append(byVersion[c.versionID], c)
	}
	validator := businesskey.New()
	var pins []ranked
	var key string
	for _, v := range e.versions {
		if v.info.Code != name.code || len(byVersion[v.id]) == 0 {
			continue
		}
		keys := terminalKeys(v, suffixes, validator)
		for _, c := range byVersion[v.id] {
			kind := strings.ToUpper(norm.NFC.String(c.kind))
			if !keys[terminalKey{"", c.norm}] && !keys[terminalKey{kind, c.norm}] {
				continue
			}
			if key != "" && c.norm != key {
				return nil
			}
			key = c.norm
			pins = append(pins, ranked{controlID: c.id, lookup: true})
		}
	}
	return pins
}

func prependPins(pins, hits []ranked) ([]ranked, []int64) {
	if len(pins) == 0 {
		return hits, nil
	}
	seen := make(map[int64]bool, len(pins))
	for _, pin := range pins {
		seen[pin.controlID] = true
	}
	out := slices.Clone(pins)
	var removed []int64
	for _, hit := range hits {
		if seen[hit.controlID] {
			removed = append(removed, hit.controlID)
		} else {
			out = append(out, hit)
		}
	}
	return out, removed
}
