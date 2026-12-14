package sanitize

import (
	"bytes"
	"errors"
	"mime"
	"strings"
	"unicode/utf8"
)

func validateEncoding(contentType string, body []byte) (string, error) {
	base, _, _ := strings.Cut(contentType, ";")
	media, _, err := mime.ParseMediaType(strings.TrimSpace(base))
	if err != nil || (media != "text/plain" && media != "text/html") {
		return "", ErrMedia
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil || charsetCount(contentType) > 1 {
		return "", errors.Join(ErrMalformed, ErrEncoding)
	}
	if cs, ok := params["charset"]; ok && !strings.EqualFold(cs, "utf-8") {
		return "", errors.Join(ErrMalformed, ErrEncoding)
	}
	if !utf8.Valid(body) || bytes.HasPrefix(body, []byte{0, 0, 0xfe, 0xff}) || bytes.HasPrefix(body, []byte{0xff, 0xfe}) || bytes.HasPrefix(body, []byte{0xfe, 0xff}) {
		return "", errors.Join(ErrMalformed, ErrEncoding)
	}
	return media, nil
}

func charsetCount(contentType string) int {
	count := 0
	quoted, escape := false, false
	start := 0
	for i := 0; i <= len(contentType); i++ {
		if i == len(contentType) || (contentType[i] == ';' && !quoted) {
			if start > 0 {
				key, value, ok := strings.Cut(contentType[start:i], "=")
				key = strings.TrimSpace(key)
				if ok && strings.HasPrefix(strings.ToLower(key), "charset*") {
					return 2
				}
				if ok && strings.EqualFold(key, "charset") {
					count++
					value = strings.TrimSpace(value)
					if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
						value = value[1 : len(value)-1]
					}
					if !strings.EqualFold(value, "utf-8") {
						return 2
					}
				}
			}
			start = i + 1
			continue
		}
		c := contentType[i]
		if escape {
			escape = false
			continue
		}
		if quoted && c == '\\' {
			escape = true
			continue
		}
		if c == '"' {
			quoted = !quoted
		}
	}
	return count
}
