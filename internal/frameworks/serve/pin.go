package serve

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"golang.org/x/text/unicode/norm"
)

type nameSpan struct {
	start, end, length int
	code               string
	alias, conflict    bool
}

func nameBoundary(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
}

func (e *Engine) referenceName(q string) (nameSpan, bool) {
	var best nameSpan
	left, right := len(q), 0
	consider := func(name, code string, alias bool) {
		literal := strings.ToUpper(norm.NFC.String(name))
		length := utf8.RuneCountInString(literal)
		if length == 0 {
			return
		}
		for from := 0; from < len(q); {
			index := strings.Index(q[from:], literal)
			if index < 0 {
				break
			}
			start := from + index
			end := start + len(literal)
			from = start + 1
			before, _ := utf8.DecodeLastRuneInString(q[:start])
			after, _ := utf8.DecodeRuneInString(q[end:])
			if !nameBoundary(before) || !nameBoundary(after) {
				continue
			}
			left, right = min(left, start), max(right, end)
			if length > best.length || length == best.length && best.alias && !alias {
				best = nameSpan{start: start, end: end, length: length, code: code, alias: alias}
			} else if start == best.start && end == best.end && best.alias == alias && best.code != code {
				best.conflict = true
			}
		}
	}
	for _, v := range e.versions {
		consider(v.info.Code, v.info.Code, false)
		for _, name := range v.aliases {
			consider(name, v.info.Code, true)
		}
	}
	return best, best.length > 0 && !best.conflict && best.start == left && best.end == right
}

func referenceToken(q string) (string, string) {
	if !strings.HasPrefix(q, " ") {
		return "", ""
	}
	q = strings.TrimLeft(q, " ")
	start := 0
	for {
		size := strings.IndexFunc(q[start:], unicode.IsSpace)
		if size < 0 {
			return q, ""
		}
		end := start + size
		if size == 0 || q[end] != ' ' {
			return q[:end], q[end:]
		}
		rest := strings.TrimLeft(q[end:], " ")
		next, _ := utf8.DecodeRuneInString(rest)
		if len(rest) == 0 || unicode.IsSpace(next) {
			return q[:end], rest
		}
		last := rune(q[end-1])
		if last == '.' && size > 1 && unicode.IsLetter(next) {
			return q[:end], rest
		}
		if !strings.ContainsRune(".-/(", last) && !strings.ContainsRune(".-/()", next) {
			return q[:end], rest
		}
		start = len(q) - len(rest)
	}
}

func (e *Engine) pin(query string, controls, allowed map[int64]*control) *control {
	q := strings.ToUpper(norm.NFC.String(query))
	name, ok := e.referenceName(q)
	if !ok {
		return nil
	}
	token, rest := referenceToken(q[name.end:])
	if !strings.ContainsAny(token, "0123456789") {
		return nil
	}
	validator := businesskey.New()
	resolve := func(text string) (*control, bool) {
		versions := make(map[int64]int)
		normalized := strings.ReplaceAll(text, " ", "")
		for i, v := range e.versions {
			if v.info.Code == name.code && validCitation(validator, v, text, normalized) {
				versions[v.id] = i
			}
		}
		var best *control
		found := false
		for _, c := range controls {
			if index, valid := versions[c.versionID]; valid && c.norm == normalized {
				found = true
				if allowed[c.id] != nil && (best == nil || index < versions[best.versionID]) {
					best = c
				}
			}
		}
		return best, found
	}
	if match, found := resolve(token); found {
		return match
	}
	suffix := token[len(token)-1]
	if !strings.ContainsRune(".,:;!?", rune(suffix)) {
		return nil
	}
	if suffix == '.' && strings.IndexFunc(q[:name.start], unicode.IsLetter) < 0 && strings.IndexFunc(rest, unicode.IsLetter) < 0 {
		return nil
	}
	match, _ := resolve(token[:len(token)-1])
	return match
}
