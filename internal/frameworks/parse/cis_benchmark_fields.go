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
	labelLines                        cisLabelLines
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
		w := newCISBodyWriter()
		if h.Profile {
			err = f.writeFields(w, *h, m, i == omission)
		} else {
			err = f.write(w, h.lines, m, false)
		}
		if err != nil {
			return nil, err
		}
		h.Body, h.blocks = w.text.String(), w.blocks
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

func (f cisText) writeFields(w *cisBodyWriter, h cisBodyHeading, m cisMain, omission bool) error {
	w.label("Assessment Status:")
	w.block(BlockText, string(h.Assessment), false)
	written := 1
	lines := h.lines
	for index, field := range cisFields() {
		if f.database && omission && index != 0 && index != 7 && index != 9 {
			continue
		}
		if f.azure && omission && (field.label == "Remediation:" || field.label == "Default Value:") {
			continue
		}
		if len(lines) == 0 {
			return fmt.Errorf("missing benchmark field")
		}
		if lines[0].kind != cisLabel || lines[0].label != field.label {
			if field.optional && (!f.aiml && !f.storage || field.label == "Additional Information:") {
				continue
			}
			if f.fieldSHA != "" && index > 0 && index < cisFieldCount-1 {
				continue
			}
			return fmt.Errorf("unexpected benchmark field")
		}
		if f.fieldSHA != "" && index == cisFieldCount-1 && written < 3 {
			return fmt.Errorf("missing benchmark field")
		}
		lines = lines[1:]
		n := 0
		for n < len(lines) && lines[n].kind != cisLabel {
			n++
		}
		if n == 0 {
			return fmt.Errorf("empty benchmark field")
		}
		w.label(field.label)
		start := w.text.Len()
		var err error
		switch field.label {
		case "Profile Applicability:":
			err = f.writeProfiles(w, lines[:n])
		case "CIS Controls:":
			if n != len(lines) || lines[0].kind != cisMappingRow {
				return fmt.Errorf("invalid benchmark controls block")
			}
			err = f.write(w, lines[:n], m, true)
		default:
			err = f.write(w, lines[:n], m, false)
		}
		if err != nil {
			return err
		}
		if strings.TrimSpace(w.text.String()[start:]) == "" {
			return fmt.Errorf("empty benchmark value")
		}
		written++
		lines = lines[n:]
	}
	return nil
}

type cisLevel uint8

func (f cisText) writeProfiles(w *cisBodyWriter, lines []cisLine) error {
	var prev cisLevel
	for i, l := range lines {
		if l.kind != cisProse {
			return fmt.Errorf("invalid benchmark profile style")
		}
		var level cisLevel
		switch l.text {
		case "• Level 1":
			level = 1
		case "• Level 2":
			level = 2
		default:
			return fmt.Errorf("unknown benchmark level")
		}
		if level <= prev {
			return fmt.Errorf("unordered benchmark levels")
		}
		if i > 0 {
			w.write("\n")
		}
		w.block(BlockText, l.text, false)
		prev = level
	}
	return nil
}

func (f cisText) write(w *cisBodyWriter, lines []cisLine, m cisMain, mapping bool) error {
	start := w.text.Len()
	var prev cisLine
	for _, l := range lines {
		if l.exclusion != "" {
			continue
		}
		if (mapping && l.kind != cisMappingRow) || (!mapping && l.kind != cisProse && l.kind != cisTableRow && l.kind != cisLiteral) {
			return fmt.Errorf("unexpected benchmark block")
		}
		rawText := l.kind != cisProse
		if w.text.Len() > start {
			switch {
			case l.ociAudit || prev.ociAudit, l.style.fieldSubhead != 0 || prev.style.fieldSubhead != 0, l.kind == cisTableRow && l.role == cisHeader || (l.kind != prev.kind && (rawText || prev.kind == cisLiteral || prev.kind == cisTableRow)):
				w.write("\n\n")
			case rawText && prev.page != l.page:
				w.write("\n")
			case rawText:
				w.write(strings.Repeat("\n", 1+l.layout.blanks))
			default:
				gap, err := m.separator(prev, l)
				if err != nil {
					return err
				}
				w.write(gap)
			}
		}
		if rawText {
			raw, err := f.unindent(l)
			if err != nil {
				return err
			}
			w.block(l.blockFormat(), raw, l.opensTable(prev))
			if second := l.layout.second; second != nil {
				extra, err := f.unindent(cisLine{layout: second})
				if err != nil {
					return err
				}
				w.write("\n")
				w.block(l.blockFormat(), extra, false)
			}
		} else {
			w.block(BlockText, l.text, false)
		}
		prev = l
	}
	return nil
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
