package docx

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

func walkDocument(ctx context.Context, data []byte, otherTokens int, emit func(xml.Token) error) error {
	p := packageReader{ctx: ctx, tokens: otherTokens}
	d := p.xmlDecoder(data)
	var stack []string
	units := 0
	bodies := 0
	leading := true
	for {
		token, err := d.Token()
		if err == io.EOF {
			if len(stack) != 0 || bodies != 1 {
				return fmt.Errorf("invalid document body")
			}
			return nil
		}
		if err != nil {
			return err
		}
		if leading {
			leading = false
			if text, ok := token.(xml.CharData); ok {
				token = xml.CharData(strings.TrimPrefix(string(text), string(rune(0xfeff))))
			}
		}
		switch t := token.(type) {
		case xml.StartElement:
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			if t.Name.Space != wordNamespace || !allowedElement(parent, t.Name.Local) {
				return fmt.Errorf("unsupported element %s under %s", t.Name.Local, parent)
			}
			if t.Name.Local == "br" {
				for _, attr := range t.Attr {
					if attr.Name.Space == wordNamespace && attr.Name.Local == "type" && attr.Value != "textWrapping" {
						return fmt.Errorf("unsupported break type")
					}
				}
			}
			if t.Name.Local == "body" {
				bodies++
				if bodies > 1 {
					return fmt.Errorf("multiple document bodies")
				}
			}
			if t.Name.Local == "p" || t.Name.Local == "tr" {
				units++
				if units > 50000 {
					return fmt.Errorf("document unit count exceeds limit")
				}
			}
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			if len(stack) == 0 {
				return fmt.Errorf("unexpected end element")
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 || stack[len(stack)-1] != "t" {
				if strings.TrimSpace(string(t)) != "" {
					return fmt.Errorf("unexpected text")
				}
			}
		}
		if emit != nil {
			if err = emit(xml.CopyToken(token)); err != nil {
				return err
			}
		}
	}
}
