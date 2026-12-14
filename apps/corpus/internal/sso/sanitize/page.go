package sanitize

import (
	"bytes"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"mime"
	"strings"

	"golang.org/x/net/html"
)

const MaxBytes = 20_000_000

var (
	ErrTooLarge  = errors.New("page too large")
	ErrMedia     = errors.New("unsupported media type")
	ErrMalformed = errors.New("malformed page")
)

type Redactions struct {
	HiddenInputs int `json:"hidden_inputs"`
	MetaTokens   int `json:"meta_tokens"`
	Nonces       int `json:"nonces"`
	Scripts      int `json:"scripts"`
}

func Page(contentType string, body []byte) ([]byte, Redactions, error) {
	var counts Redactions
	if len(body) > MaxBytes {
		return nil, counts, ErrTooLarge
	}
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, counts, ErrMedia
	}
	switch strings.ToLower(media) {
	case "text/plain":
		return body, counts, nil
	case "text/html", "application/xhtml+xml":
	default:
		return nil, counts, ErrMedia
	}
	z := html.NewTokenizer(bytes.NewReader(body))
	var out, script bytes.Buffer
	inline := false
	for {
		kind := z.Next()
		raw := bytes.Clone(z.Raw())
		if kind == html.ErrorToken {
			if err := z.Err(); err != io.EOF {
				return nil, Redactions{}, fmt.Errorf("tokenize page: %w", err)
			}
			if inline || len(raw) > 0 {
				return nil, Redactions{}, ErrMalformed
			}
			return out.Bytes(), counts, nil
		}
		if inline {
			if kind == html.EndTagToken {
				name, _ := z.TagName()
				if string(name) == "script" {
					writeScript(&out, &script, &counts)
					inline = false
					out.Write(raw)
					continue
				}
			}
			script.Write(raw)
			continue
		}
		switch kind {
		case html.CommentToken, html.DoctypeToken:
			if !completeDeclaration(raw) {
				return nil, Redactions{}, ErrMalformed
			}
			out.Write(raw)
		case html.StartTagToken, html.SelfClosingTagToken:
			token := z.Token()
			names, attrs := tagAttributes(raw)
			token.Attr = attrs
			if token.Data == "script" {
				inline = true
			}
			if redact(&token, &counts) {
				out.WriteString(renderTag(names, token, kind == html.SelfClosingTagToken))
			} else {
				out.Write(raw)
			}
		default:
			out.Write(raw)
		}
	}
}

func completeDeclaration(raw []byte) bool {
	if bytes.HasPrefix(raw, []byte("<!--")) {
		return bytes.HasSuffix(raw, []byte("-->")) || bytes.HasSuffix(raw, []byte("--!>")) || bytes.Equal(raw, []byte("<!-->"))
	}
	return bytes.HasSuffix(raw, []byte(">"))
}

func writeScript(out, script *bytes.Buffer, counts *Redactions) {
	text := script.String()
	if containsAny(text, "token", "csrf", "verification", "session", "nonce", "cookie") {
		counts.Scripts++
	} else {
		out.WriteString(text)
	}
	script.Reset()
}

func containsAny(value string, words ...string) bool {
	value = strings.ToLower(value)
	for _, word := range words {
		if strings.Contains(value, word) {
			return true
		}
	}
	return false
}

func redact(token *html.Token, counts *Redactions) bool {
	hidden, meta := false, false
	for _, attr := range token.Attr {
		if token.Data == "input" && attr.Key == "type" && strings.EqualFold(attr.Val, "hidden") {
			hidden = true
		}
		if token.Data == "meta" && (attr.Key == "name" || attr.Key == "http-equiv") && containsAny(attr.Val, "token", "csrf", "verification") {
			meta = true
		}
	}
	changed, hiddenRemoved, metaRemoved := false, false, false
	for i := range token.Attr {
		attr := &token.Attr[i]
		if attr.Val == "" {
			continue
		}
		switch {
		case attr.Key == "nonce":
			attr.Val = ""
			counts.Nonces++
			changed = true
		case hidden && attr.Key == "value":
			attr.Val = ""
			hiddenRemoved = true
			changed = true
		case meta && attr.Key == "content":
			attr.Val = ""
			metaRemoved = true
			changed = true
		}
	}
	if hiddenRemoved {
		counts.HiddenInputs++
	}
	if metaRemoved {
		counts.MetaTokens++
	}
	return changed
}

func renderTag(names []string, token html.Token, selfClosing bool) string {
	var out strings.Builder
	out.WriteByte('<')
	if len(names) > 0 {
		out.WriteString(names[0])
	} else {
		out.WriteString(token.Data)
	}
	for i, attr := range token.Attr {
		out.WriteByte(' ')
		if i+1 < len(names) {
			out.WriteString(names[i+1])
		} else {
			out.WriteString(attr.Key)
		}
		out.WriteString(`="`)
		out.WriteString(stdhtml.EscapeString(attr.Val))
		out.WriteByte('"')
	}
	if selfClosing {
		out.WriteByte('/')
	}
	out.WriteByte('>')
	return out.String()
}

func tagAttributes(raw []byte) ([]string, []html.Attribute) {
	var names []string
	var attrs []html.Attribute
	i := 1
	for i < len(raw) && !space(raw[i]) && raw[i] != '/' && raw[i] != '>' {
		i++
	}
	names = append(names, string(raw[1:i]))
	for i < len(raw) {
		for i < len(raw) && (space(raw[i]) || raw[i] == '/') {
			i++
		}
		if i >= len(raw) || raw[i] == '>' {
			break
		}
		start := i
		if raw[i] == '=' {
			i++
		}
		for i < len(raw) && !space(raw[i]) && raw[i] != '=' && raw[i] != '/' && raw[i] != '>' {
			i++
		}
		if i == start {
			i++
			continue
		}
		names = append(names, string(raw[start:i]))
		for i < len(raw) && space(raw[i]) {
			i++
		}
		if i < len(raw) && raw[i] == '=' {
			i++
			for i < len(raw) && space(raw[i]) {
				i++
			}
			if i < len(raw) && (raw[i] == '\'' || raw[i] == '"') {
				quote := raw[i]
				i++
				for i < len(raw) && raw[i] != quote {
					i++
				}
				if i < len(raw) {
					i++
				}
			} else {
				for i < len(raw) && !space(raw[i]) && raw[i] != '>' {
					i++
				}
			}
		}
		z := html.NewTokenizer(strings.NewReader("<x " + string(raw[start:i]) + ">"))
		z.Next()
		parsed := z.Token()
		if len(parsed.Attr) > 0 {
			attrs = append(attrs, parsed.Attr[0])
		} else {
			names = names[:len(names)-1]
		}
	}
	return names, attrs
}

func space(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }
