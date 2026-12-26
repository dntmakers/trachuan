package parse

import (
	"fmt"
	"strings"
)

type cisTableBand struct {
	closed    bool
	continued bool
	page      int
	vertical  cisBand
	columns   cisBandSet
	header    []string
}

type cisText struct {
	subheads                          []cisFieldSubhead
	fieldSHA                          string
	azure, compute, database, storage bool
	azureBands                        cisAzureBands
	aws, oci, aiml                    bool
	tables                            cisMeasuredSet[cisTableBand]
	margin                            int
	baseline                          float64
	grid                              cisSmallGrid
	proseHeight, codeHeight           cisBand
	mapping                           cisMapping
}

func cisReadFields(in PDFInputs, first int, g cisGeometry, m cisMain, f cisText) ([]cisBodyHeading, error) {
	if err := g.validate(&m, &f, nil, nil); err != nil {
		return nil, err
	}
	pages, err := f.documentPages(in, first, g, first, first+len(in.Layout), m)
	if err != nil {
		return nil, err
	}
	return cisPrepareFields(g, m, f, pages, nil)
}

func cisPrepareFields(g cisGeometry, m cisMain, f cisText, pages [][]cisLine, rows []cisChecklistRow) ([]cisBodyHeading, error) {
	headings, err := cisWalkPrepared(g, m, &f, pages)
	if err != nil {
		return nil, err
	}
	if err = f.checkSubheads(headings, rows); err != nil {
		return nil, err
	}
	omission, err := f.omissionIndex(rows, headings)
	if err != nil {
		return nil, err
	}
	if f.usesComputeHeadings() && !f.computeOwners(rows, headings) {
		return nil, fmt.Errorf("invalid benchmark section inventory")
	}
	if f.oci && !cisOCIAuditInventory(headings) {
		return nil, fmt.Errorf("invalid benchmark audit inventory")
	}
	for i := range headings {
		h := &headings[i]
		if h.Profile {
			h.Body, err = f.fields(*h, m, i == omission)
		} else {
			h.Body, err = f.text(h.lines, m)
		}
		if err != nil {
			return nil, err
		}
	}
	return headings, nil
}

type cisField struct {
	label    string
	optional bool
}

const cisFieldCount = 10

func cisFields() [cisFieldCount]cisField {
	return [...]cisField{
		{"Profile Applicability:", false}, {"Description:", false}, {"Rationale:", false}, {"Impact:", true},
		{"Audit:", false}, {"Remediation:", false}, {"Default Value:", true}, {"References:", false},
		{"Additional Information:", true}, {"CIS Controls:", false},
	}
}

func (f cisText) fields(h cisBodyHeading, m cisMain, omission bool) (string, error) {
	blocks := []string{"Assessment Status:\n" + string(h.Assessment)}
	lines := h.lines
	for index, field := range cisFields() {
		if f.database && omission && index != 0 && index != 7 && index != 9 {
			continue
		}
		if f.azure && omission && (field.label == "Remediation:" || field.label == "Default Value:") {
			continue
		}
		if len(lines) == 0 {
			return "", fmt.Errorf("missing benchmark field")
		}
		if lines[0].kind != cisLabel || lines[0].label != field.label {
			if field.optional && (!f.aiml && !f.storage || field.label == "Additional Information:") {
				continue
			}
			if f.fieldSHA != "" && index > 0 && index < cisFieldCount-1 {
				continue
			}
			return "", fmt.Errorf("unexpected benchmark field")
		}
		if f.fieldSHA != "" && index == cisFieldCount-1 && len(blocks) < 3 {
			return "", fmt.Errorf("missing benchmark field")
		}
		lines = lines[1:]
		n := 0
		for n < len(lines) && lines[n].kind != cisLabel {
			n++
		}
		if n == 0 {
			return "", fmt.Errorf("empty benchmark field")
		}
		var value string
		var err error
		switch field.label {
		case "Profile Applicability:":
			value, err = f.profiles(lines[:n])
		case "CIS Controls:":
			if n != len(lines) || lines[0].kind != cisMappingRow {
				return "", fmt.Errorf("invalid benchmark controls block")
			}
			value, err = f.render(lines[:n], m, true)
		default:
			value, err = f.text(lines[:n], m)
		}
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(value) == "" {
			return "", fmt.Errorf("empty benchmark value")
		}
		blocks = append(blocks, field.label+"\n"+value)
		lines = lines[n:]
	}
	return strings.Join(blocks, "\n\n"), nil
}

type cisLevel uint8

func (f cisText) profiles(lines []cisLine) (string, error) {
	var prev cisLevel
	var values []string
	for _, l := range lines {
		if l.kind != cisProse {
			return "", fmt.Errorf("invalid benchmark profile style")
		}
		var level cisLevel
		switch l.text {
		case "• Level 1":
			level = 1
		case "• Level 2":
			level = 2
		default:
			return "", fmt.Errorf("unknown benchmark level")
		}
		if level <= prev {
			return "", fmt.Errorf("unordered benchmark levels")
		}
		values = append(values, l.text)
		prev = level
	}
	return strings.Join(values, "\n"), nil
}

func (f cisText) text(lines []cisLine, m cisMain) (string, error) {
	return f.render(lines, m, false)
}

func (f cisText) render(lines []cisLine, m cisMain, mapping bool) (string, error) {
	var b strings.Builder
	var prev cisLine
	for _, l := range lines {
		if l.exclusion != "" {
			continue
		}
		if (mapping && l.kind != cisMappingRow) || (!mapping && l.kind != cisProse && l.kind != cisTableRow && l.kind != cisLiteral) {
			return "", fmt.Errorf("unexpected benchmark block")
		}
		rawText := l.kind != cisProse
		if b.Len() > 0 {
			switch {
			case l.ociAudit || prev.ociAudit, l.style.fieldSubhead != 0 || prev.style.fieldSubhead != 0, l.kind == cisTableRow && l.role == cisHeader || (l.kind != prev.kind && (rawText || prev.kind == cisLiteral || prev.kind == cisTableRow)):
				b.WriteString("\n\n")
			case rawText && prev.page != l.page:
				b.WriteByte('\n')
			case rawText:
				b.WriteString(strings.Repeat("\n", 1+l.layout.blanks))
			default:
				gap, err := m.separator(prev, l)
				if err != nil {
					return "", err
				}
				b.WriteString(gap)
			}
		}
		if rawText {
			raw, err := f.unindent(l)
			if err != nil {
				return "", err
			}
			b.WriteString(raw)
			if second := l.layout.second; second != nil {
				extra, err := f.unindent(cisLine{layout: second})
				if err != nil {
					return "", err
				}
				b.WriteByte('\n')
				b.WriteString(extra)
			}
		} else {
			b.WriteString(l.text)
		}
		prev = l
	}
	return b.String(), nil
}

func cisListItem(text string) bool {
	marker, _, ok := strings.Cut(text, " ")
	if !ok {
		return false
	}
	if marker == "•" || marker == "-" {
		return true
	}
	return (strings.HasSuffix(marker, ".") || strings.HasSuffix(marker, ")")) && isoPageNumber(marker[:len(marker)-1])
}
