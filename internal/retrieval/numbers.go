package retrieval

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	NumberNormalizationVersion  = "document-number/2"
	NumberNormalizationVersion2 = "document-number/2"
	NumberNormalizationVersion3 = "document-number/3"
)

func NumberNormalizer(version string) (func(string) string, bool) {
	switch version {
	case NumberNormalizationVersion2:
		return NormalizeNumberV2, true
	case NumberNormalizationVersion3:
		return NormalizeNumberV3, true
	default:
		return nil, false
	}
}

func NormalizeNumber(s string) string {
	return NormalizeNumberV2(s)
}

func NormalizeNumberV3(s string) string {
	return norm.NFC.String(strings.Join(strings.Fields(NormalizeNumberV2(s)), " "))
}

func NormalizeNumberV2(s string) string {
	s = strings.ToUpper(norm.NFC.String(strings.TrimSpace(s)))
	s = strings.NewReplacer("Đ", "D", "А", "A", "В", "B", "Е", "E", "К", "K", "М", "M", "Н", "H", "О", "O", "Р", "P", "С", "C", "Т", "T", "Х", "X").Replace(s)
	var b strings.Builder
	r := []rune(s)
	for i, c := range r {
		if unicode.IsSpace(c) {
			j := i - 1
			for j >= 0 && unicode.IsSpace(r[j]) {
				j--
			}
			k := i + 1
			for k < len(r) && unicode.IsSpace(r[k]) {
				k++
			}
			if (j >= 0 && (r[j] == '/' || r[j] == '-')) || (k < len(r) && (r[k] == '/' || r[k] == '-')) {
				continue
			}
		}
		b.WriteRune(c)
	}
	return b.String()
}

var referencePattern = regexp.MustCompile(`[0-9]{1,4}[\s\p{Z}]*/[\s\p{Z}]*(?:[0-9]{4}[\s\p{Z}]*/[\s\p{Z}]*)?[\p{Latin}][\p{Latin}0-9]*(?:[\s\p{Z}]*-[\s\p{Z}]*[\p{Latin}0-9]+)*`)

func ParseReferences(q string) ([]string, error) {
	return parseReferences(q, NormalizeNumber)
}

func parseReferences(q string, normalize func(string) string) ([]string, error) {
	if !utf8.ValidString(q) {
		return nil, errors.New("invalid UTF-8")
	}
	var out []string
	for _, loc := range referencePattern.FindAllStringIndex(q, -1) {
		if loc[0] > 0 {
			c, _ := utf8.DecodeLastRuneInString(q[:loc[0]])
			if unicode.IsLetter(c) || unicode.IsDigit(c) {
				continue
			}
		}
		if loc[1] < len(q) {
			c, _ := utf8.DecodeRuneInString(q[loc[1]:])
			if unicode.IsLetter(c) || unicode.IsDigit(c) {
				continue
			}
		}
		s := q[loc[0]:loc[1]]
		if utf8.RuneCountInString(s) > 128 || len(out) >= 8 {
			return nil, errors.New("document reference limit exceeded")
		}
		out = append(out, normalize(s))
	}
	return out, nil
}
