package sanitize

import (
	"bytes"
	"errors"
	stdhtml "html"
	"mime"
	"strings"

	"golang.org/x/net/html"
)

type valueSpan struct {
	start, end int
	unquoted   bool
	kind       byte
}

func rewriteTag(raw []byte, name string, counts *Redactions) ([]byte, error) {
	i := 1
	for i < len(raw) && !space(raw[i]) && raw[i] != '/' && raw[i] != '>' {
		i++
	}
	var spans []valueSpan
	hidden, meta, httpEquiv := false, false, false
	var contentValues []string
	for {
		for i < len(raw) && (space(raw[i]) || raw[i] == '/') {
			i++
		}
		if i >= len(raw) || raw[i] == '>' {
			break
		}
		start := i
		if i < len(raw) && raw[i] == '=' {
			i++
		}
		for i < len(raw) && !space(raw[i]) && raw[i] != '=' && raw[i] != '/' && raw[i] != '>' {
			i++
		}
		if start == i {
			return nil, ErrMalformed
		}
		key := strings.ToLower(string(raw[start:i]))
		for i < len(raw) && space(raw[i]) {
			i++
		}
		valueStart, valueEnd := i, i
		unquoted := false
		if i < len(raw) && raw[i] == '=' {
			i++
			for i < len(raw) && space(raw[i]) {
				i++
			}
			if i < len(raw) && (raw[i] == '\'' || raw[i] == '"') {
				quote := raw[i]
				i++
				valueStart = i
				for i < len(raw) && raw[i] != quote {
					i++
				}
				if i >= len(raw) {
					return nil, ErrMalformed
				}
				valueEnd = i
				i++
			} else {
				valueStart = i
				unquoted = true
				for i < len(raw) && !space(raw[i]) && raw[i] != '>' {
					i++
				}
				valueEnd = i
			}
		}
		var value string
		if key == "type" || key == "name" || key == "http-equiv" || key == "charset" || key == "content" || key == "nonce" || key == "value" {
			value = stdhtml.UnescapeString(string(raw[valueStart:valueEnd]))
		}
		switch key {
		case "type":
			if name == "input" && strings.EqualFold(value, "hidden") {
				hidden = true
			}
		case "name", "http-equiv":
			if name == "meta" && containsAny(value, "token", "csrf", "verification") {
				meta = true
			}
			if name == "meta" && key == "http-equiv" && strings.EqualFold(value, "content-type") {
				httpEquiv = true
			}
		case "charset":
			if name == "meta" && !strings.EqualFold(value, "utf-8") {
				return nil, errors.Join(ErrMalformed, ErrEncoding)
			}
		case "content":
			if name == "meta" {
				contentValues = append(contentValues, value)
			}
		}
		var kind byte
		switch key {
		case "nonce":
			kind = 'n'
		case "value":
			if name == "input" {
				kind = 'v'
			}
		case "content":
			if name == "meta" {
				kind = 'c'
			}
		}
		if kind != 0 && len(value) > 0 {
			if len(spans) >= MaxBytes/32 {
				return nil, ErrTooLarge
			}
			spans = append(spans, valueSpan{valueStart, valueEnd, unquoted, kind})
		}
	}
	if httpEquiv {
		for _, value := range contentValues {
			_, params, err := mime.ParseMediaType(value)
			if err != nil || charsetCount(value) > 1 {
				return nil, errors.Join(ErrMalformed, ErrEncoding)
			}
			if cs, ok := params["charset"]; ok && !strings.EqualFold(cs, "utf-8") {
				return nil, errors.Join(ErrMalformed, ErrEncoding)
			}
		}
	}
	var out bytes.Buffer
	pos := 0
	for _, s := range spans {
		if s.kind == 'v' && !hidden || s.kind == 'c' && !meta {
			continue
		}
		out.Write(raw[pos:s.start])
		if s.unquoted {
			out.WriteString(`""`)
		}
		pos = s.end
		switch s.kind {
		case 'n':
			counts.Nonces++
		case 'v':
			counts.HiddenInputs++
		case 'c':
			counts.MetaTokens++
		}
	}
	if pos == 0 {
		return raw, nil
	}
	out.Write(raw[pos:])
	if out.Len() > MaxBytes {
		return nil, ErrTooLarge
	}
	result := out.Bytes()
	if !sameAttributes(raw, result) {
		return nil, ErrMalformed
	}
	return result, nil
}

func sameAttributes(before, after []byte) bool {
	a, b := html.NewTokenizer(bytes.NewReader(before)), html.NewTokenizer(bytes.NewReader(after))
	if a.Next() != b.Next() {
		return false
	}
	an, am := a.TagName()
	bn, bm := b.TagName()
	if !bytes.Equal(an, bn) {
		return false
	}
	for am && bm {
		ak, av, nextA := a.TagAttr()
		bk, bv, nextB := b.TagAttr()
		if !bytes.Equal(ak, bk) || (!bytes.Equal(av, bv) && len(bv) != 0) {
			return false
		}
		am, bm = nextA, nextB
	}
	return am == bm
}
