package docx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

type tokenGuard struct {
	p       *packageReader
	raw     *xml.Decoder
	depth   int
	leading bool
	rooted  bool
}

func (p *packageReader) xmlDecoder(data []byte) *xml.Decoder {
	return xml.NewTokenDecoder(&tokenGuard{p: p, raw: xml.NewDecoder(bytes.NewReader(data)), leading: true})
}

func (g *tokenGuard) Token() (xml.Token, error) {
	if err := g.p.ctx.Err(); err != nil {
		return nil, err
	}
	token, err := g.raw.RawToken()
	if err != nil {
		return nil, err
	}
	if g.p.tokens++; g.p.tokens > maxXMLTokens {
		return nil, errors.New("XML token count exceeds limit")
	}
	leading := g.leading
	g.leading = false
	switch t := token.(type) {
	case xml.StartElement:
		if g.depth == 0 {
			if g.rooted {
				return nil, errors.New("XML element after the root element")
			}
			g.rooted = true
		}
		if g.depth++; g.depth > maxXMLDepth {
			return nil, errors.New("XML depth exceeds limit")
		}
	case xml.EndElement:
		g.depth--
	case xml.Directive:
		return nil, errors.New("XML directive refused")
	case xml.ProcInst:
		if !leading || t.Target != "xml" {
			return nil, errors.New("XML processing instruction refused")
		}
	case xml.CharData:
		text := string(t)
		if leading {
			text = strings.TrimPrefix(text, "\ufeff")
			g.leading = text == ""
		}
		if g.depth == 0 && strings.Trim(text, " \t\r\n") != "" {
			return nil, errors.New("XML text outside the root element")
		}
	}
	return token, nil
}

func (p *packageReader) decodeXML(data []byte, out any) error {
	d := p.xmlDecoder(data)
	if err := d.Decode(out); err != nil {
		return err
	}
	for {
		_, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
