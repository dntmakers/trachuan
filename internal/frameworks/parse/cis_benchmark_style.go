package parse

import "fmt"

type cisStyle struct {
	computeWitness, fieldSubhead                       int
	anchor                                             bool
	marker, wide, inline, wrap, isolated, proportional bool
	kind                                               cisBlockKind
	heading                                            int
	label, labelConflict, header                       bool
}

func cisStyleKind(l cisLine, m cisMain, f *cisText) (cisStyle, error) {
	if style, ok, err := f.subheadStyle(l, m); ok || err != nil {
		return style, err
	}
	if f != nil && f.azureWords() {
		s, err := f.azureStyle(l, m)
		if err == nil && f.usesComputeHeadings() && s.kind == cisHeading {
			return f.computeHeadingStyle(l, m, s)
		}
		return s, err
	}
	var style cisStyle
	count := 0
	match := func(band cisBand, kind cisBlockKind, heading int) {
		switch band.position(l, cisHeight) {
		case cisInside:
			style.kind = kind
			style.heading = heading
			count++
		case cisStraddles:
			count += 2
		}
	}
	for i, band := range m.heights.active() {
		match(band, cisHeading, i)
	}
	if f != nil {
		match(f.proseHeight, cisProse, 0)
		match(f.codeHeight, cisLiteral, 0)
	} else {
		match(m.labelHeight, cisProse, 0)
	}
	if count != 1 {
		return cisStyle{}, fmt.Errorf("ambiguous benchmark line style")
	}
	if style.kind == cisProse {
		label := m.labelHeight.position(l, cisHeight)
		if label == cisStraddles {
			return cisStyle{}, fmt.Errorf("mixed benchmark label style")
		}
		if label == cisInside && m.labelLeft.position(l, cisLeft) == cisInside {
			widths := m.labelWidths.active()
			style.label = false
			for _, width := range widths {
				if width.position(l, cisWidth) == cisInside {
					style.label = true
				}
			}
		}
		if f != nil {
			style.header = f.mapping.headerHeight.position(l, cisHeight) == cisInside
		}
	}
	return style, nil
}
