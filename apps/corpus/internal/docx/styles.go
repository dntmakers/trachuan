package docx

import (
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strings"
)

const stylesRelationship = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles"
const stylesContentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"

func (p *packageReader) readStyles(main string, types contentTypes, rels relationships) error {
	var target string
	for _, rel := range rels.Items {
		if rel.Type != stylesRelationship {
			if strings.Contains(strings.ToLower(path.Base(rel.Type)), "style") {
				return fmt.Errorf("unsupported styles relationship")
			}
			continue
		}
		if target != "" || (rel.TargetMode != "" && rel.TargetMode != "Internal") || !canonicalName(rel.Target) {
			return fmt.Errorf("invalid styles relationship")
		}
		target = path.Join(path.Dir(main), rel.Target)
	}
	for _, entry := range types.Overrides {
		if entry.ContentType == stylesContentType && (target == "" || entry.PartName != "/"+target) {
			return fmt.Errorf("unbound styles part")
		}
	}
	if target == "" {
		return nil
	}
	if effectiveContentType(types, target) != stylesContentType {
		return fmt.Errorf("invalid styles content type")
	}
	data, err := p.read(target, true)
	if err != nil {
		return err
	}
	if err = p.validateStyles(data); err != nil {
		return fmt.Errorf("styles: %w", err)
	}
	return nil
}

func (p *packageReader) validateStyles(data []byte) error {
	d := p.xmlDecoder(data)
	var stack []xml.Name
	propertyDepth := 0
	root := false
	for {
		token, err := d.Token()
		if err == io.EOF {
			if !root || len(stack) != 0 {
				return fmt.Errorf("invalid styles root")
			}
			return nil
		}
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if len(stack) == 0 {
				if t.Name.Space != wordNamespace || t.Name.Local != "styles" {
					return fmt.Errorf("invalid styles root")
				}
				root = true
			}
			if t.Name.Space == wordNamespace && oneOf(t.Name.Local, "vanish", "specVanish", "webHidden", "numPr") {
				return fmt.Errorf("unsupported style property %s", t.Name.Local)
			}
			if propertyDepth > 0 {
				parent := stack[len(stack)-1]
				if t.Name.Space != wordNamespace || !allowedElement(parent.Local, t.Name.Local) {
					return fmt.Errorf("unsupported style property %s", t.Name.Local)
				}
			} else if t.Name.Space == wordNamespace && oneOf(t.Name.Local, "pPr", "rPr") {
				propertyDepth = len(stack) + 1
			}
			stack = append(stack, t.Name)
		case xml.EndElement:
			if len(stack) == propertyDepth {
				propertyDepth = 0
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if propertyDepth > 0 && strings.TrimSpace(string(t)) != "" {
				return fmt.Errorf("unexpected style property text")
			}
		}
	}
}
