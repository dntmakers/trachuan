package knowledge

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type dateToken struct {
	token string
	date  string
}

func literalDateProof(text, quote string, tokens []dateToken) bool {
	if quote == "" || len(tokens) == 0 || !utf8.ValidString(text) || !utf8.ValidString(quote) {
		return false
	}
	for _, token := range tokens {
		if !validDateToken(token) {
			return false
		}
	}
	for offset := 0; offset <= len(text)-len(quote); {
		index := strings.Index(text[offset:], quote)
		if index < 0 {
			return false
		}
		start := offset + index
		valid := true
		for _, token := range tokens {
			if !dateTokenInQuote(text, quote, start, token.token) {
				valid = false
				break
			}
		}
		if valid {
			return true
		}
		offset = start + 1
	}
	return false
}

func dateTokenInQuote(text, quote string, quoteStart int, token string) bool {
	for offset := 0; offset <= len(quote)-len(token); {
		index := strings.Index(quote[offset:], token)
		if index < 0 {
			return false
		}
		start := quoteStart + offset + index
		end := start + len(token)
		if dateBoundary(text[:start], true) && dateBoundary(text[end:], false) {
			return true
		}
		offset += index + 1
	}
	return false
}

func dateBoundary(text string, before bool) bool {
	if text == "" {
		return true
	}
	var r rune
	if before {
		r, _ = utf8.DecodeLastRuneInString(text)
	} else {
		r, _ = utf8.DecodeRuneInString(text)
	}
	return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.Is(unicode.Nd, r) && r != '/' && r != '-' && r != '.'
}

func validDateToken(value dateToken) bool {
	pattern := regexp.MustCompile(`^(?:([0-9]{1,2})/([0-9]{1,2})/([0-9]{4})|ngày[[:space:]]+([0-9]{1,2})[[:space:]]+tháng[[:space:]]+([0-9]{1,2})[[:space:]]+năm[[:space:]]+([0-9]{4}))$`)
	parts := pattern.FindStringSubmatch(value.token)
	if parts == nil {
		return false
	}
	day, month, year := parts[1], parts[2], parts[3]
	if day == "" {
		day, month, year = parts[4], parts[5], parts[6]
	}
	d, _ := strconv.Atoi(day)
	m, _ := strconv.Atoi(month)
	y, _ := strconv.Atoi(year)
	if y == 0 || d == 0 || m == 0 {
		return false
	}
	date := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return date.Year() == y && int(date.Month()) == m && date.Day() == d && date.Format("2006-01-02") == value.date
}
