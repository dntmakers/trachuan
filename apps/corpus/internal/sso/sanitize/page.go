package sanitize

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
)

const MaxBytes = 20_000_000

var (
	ErrTooLarge  = errors.New("page too large")
	ErrMedia     = errors.New("unsupported media type")
	ErrMalformed = errors.New("malformed page")
	ErrEncoding  = errors.New("invalid page encoding")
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
	media, err := validateEncoding(contentType, body)
	if err != nil {
		return nil, counts, err
	}
	if media == "text/plain" {
		return body, counts, nil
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
			if out.Len() > MaxBytes {
				return nil, Redactions{}, ErrTooLarge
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
			if len(raw) > 5 && bytes.HasPrefix(raw, []byte("<?xml")) && space(raw[5]) {
				decoder := xml.NewDecoder(bytes.NewReader(raw))
				decoder.CharsetReader = func(string, io.Reader) (io.Reader, error) { return nil, ErrEncoding }
				if _, err := decoder.Token(); err != nil {
					if errors.Is(err, ErrEncoding) {
						return nil, Redactions{}, errors.Join(ErrMalformed, ErrEncoding)
					}
					return nil, Redactions{}, ErrMalformed
				}
			}
			if !completeDeclaration(raw) {
				return nil, Redactions{}, ErrMalformed
			}
			out.Write(raw)
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			if string(name) == "script" {
				inline = true
			}
			tag, err := rewriteTag(raw, string(name), &counts)
			if err != nil {
				return nil, Redactions{}, err
			}
			if out.Len()+len(tag) > MaxBytes {
				return nil, Redactions{}, ErrTooLarge
			}
			out.Write(tag)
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

func space(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }
