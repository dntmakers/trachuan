package parse

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type cisGeometry struct {
	width, height, baselineTolerance              float64
	lineOverlap                                   float64
	headerY, contentX, contentY, footerX, footerY cisBand
	regionTop, regionLeft, regionHeight           cisBand
}

type cisMeasuredSet[T any] struct {
	count int
	slots [10]T
}

type cisBandSet = cisMeasuredSet[cisBand]

func (s *cisMeasuredSet[T]) active() []T {
	if s.count < 1 || s.count > len(s.slots) {
		return nil
	}
	return s.slots[:s.count:s.count]
}

func (s *cisMeasuredSet[T]) valid(minimum int, empty func(T) bool) bool {
	if s.count < minimum || s.count > len(s.slots) {
		return false
	}
	for i, item := range s.slots {
		if empty(item) != (i >= s.count) {
			return false
		}
	}
	return true
}

type cisBandRelation struct {
	field, set, parent string
	bands              []cisBand
	unset              bool
}

func (g cisGeometry) relations(m *cisMain, f *cisText, s *cisSummary, r *cisRegions) []cisBandRelation {
	var relations []cisBandRelation
	declare := func(field, set, parent string, bands ...cisBand) {
		relations = append(relations, cisBandRelation{field: field, set: set, parent: parent, bands: bands})
	}
	measured := func(field, set, parent string, bands cisBandSet, want int) {
		if !bands.valid(1, func(b cisBand) bool { return b == (cisBand{}) }) || want > 0 && want != bands.count {
			declare(field, set, parent)
			return
		}
		declare(field, set, parent, bands.active()...)
	}
	const x, y = "geometry.contentX", "geometry.contentY"
	declare("geometry.headerY", "furniture", "pageY", g.headerY)
	declare(y, "furniture", "pageY", g.contentY)
	declare("geometry.footerY", "furniture", "pageY", g.footerY)
	declare(x, "", "pageX", g.contentX)
	declare("geometry.footerX", "", "pageX", g.footerX)
	declare("geometry.regionTop", "", y, g.regionTop)
	declare("geometry.regionLeft", "", x, g.regionLeft)
	declare("geometry.regionHeight", "styles", "height", g.regionHeight)
	if m != nil {
		declare("main.firstTop", "", y, m.firstTop)
		declare("main.top", "", y, m.top)
		declare("main.left", "", x, m.left)
		measured("main.heights", "styles", "height", m.heights, 0)
		declare("main.labelLeft", "", x, m.labelLeft)
		measured("main.labelWidths", "widths", "width", m.labelWidths, 0)
		set := ""
		if f == nil {
			set = "styles"
		}
		declare("main.labelHeight", set, "height", m.labelHeight)
	}
	if s != nil {
		declare("summary.id", "summary columns", x, s.id)
		declare("summary.title", "summary columns", x, s.title)
		declare("summary.yes", "summary columns", x, s.yes)
		declare("summary.no", "summary columns", x, s.no)
		if s.headerPinned() {
			declare("summary.yesHeader", "header bands", x, s.yesHeader)
			declare("summary.noHeader", "header bands", x, s.noHeader)
		} else {
			relations = append(relations, cisBandRelation{field: "summary.yesHeader", parent: x, unset: true}, cisBandRelation{field: "summary.noHeader", parent: x, unset: true})
		}
		if s.pageLocal {
			measured("summary.gaps", "summary gaps", "height", s.gaps, 2)
		} else {
			declare("summary.rowStartLeft", "summary indentation", "summary.title", s.rowStartLeft)
			declare("summary.wrapLeft", "summary indentation", "summary.title", s.wrapLeft)
			declare("summary.continuation", "summary break", y, s.continuation)
			declare("summary.bottom", "summary break", y, s.bottom)
		}
		declare("summary.firstHeader", "", y, s.firstHeader)
		declare("summary.header", "", y, s.header)
	}
	if f != nil {
		declare("text.proseHeight", "styles", "height", f.proseHeight)
		declare("text.codeHeight", "styles", "height", f.codeHeight)
		if f.aiml {
			a := cisAIMLAppendix()
			declare("appendix.columns", "appendix columns", x, a.id, a.title, a.yes, a.no)
			measured("appendix.gaps", "appendix gaps", "height", a.gaps, 2)
		}
		if f.azureWords() {
			measured("text.azureBands.prose", "styles", "height", f.azureBands.prose, 2)
			declare("text.azureBands.marker", "styles", "height", f.azureBands.marker)
			declare("text.azureBands.large", "styles", "height", f.azureBands.large)
		}
		for i, table := range f.tables.active() {
			declare("text.tables.vertical", "table regions "+strconv.Itoa(table.page), y, table.vertical)
			measured("text.tables.columns", "table columns "+strconv.Itoa(i), x, table.columns, len(table.header))
		}
		t := &f.mapping
		if t.pageLocal {
			measured("text.mapping.layoutColumns", "mapping layout columns", "layout", t.layoutColumns, 2)
			measured("text.mapping.offsets", "", "layout", t.offsets, 3)
			measured("text.mapping.gaps", "mapping gaps", "height", t.gaps, 2)
		} else {
			measured("text.mapping.layoutColumns", "mapping layout columns", "layout", t.layoutColumns, 5)

			declare("text.mapping.rowStartLeft", "mapping indentation", "text.mapping.columns[1]", t.rowStartLeft)
			declare("text.mapping.wrapLeft", "mapping indentation", "text.mapping.columns[1]", t.wrapLeft)

			declare("text.mapping.continuation", "mapping break", y, t.continuation)
			declare("text.mapping.bottom", "mapping break", y, t.bottom)
		}
		measured("text.mapping.columns", "mapping columns", x, t.columns, 5)
		declare("text.mapping.headerHeight", "", "text.proseHeight", t.headerHeight)
	}
	if r != nil {
		measured("regions.introTop", "", y, r.introTop, len(r.intro))
		declare("regions.introHeight", "", "height", r.introHeight)
		declare("regions.secondTop", "", y, r.secondTop)
		if f == nil || !f.aiml {
			declare("regions.historyTop", "", y, r.historyTop)
			measured("regions.historyColumns", "history columns", x, r.historyColumns, 3)
		}
	}
	return relations
}

func cisCellTolerances(center, containment, header float64) bool {
	return center >= 0 && containment >= 0 && header >= 0 && max(center, containment, header) < math.Inf(1)
}

func (g cisGeometry) validate(m *cisMain, f *cisText, s *cisSummary, r *cisRegions) error {
	parents := map[string]cisBand{
		"layout": {0, 50_000_000}, "pageX": {0, g.width}, "pageY": {0, g.height},
		"height": {0, g.contentY.max - g.contentY.min}, "width": {0, g.contentX.max - g.contentX.min},
	}
	if s != nil {
		if err := s.validateHeaderBands(); err != nil {
			return err
		}
	}
	if f != nil && r != nil {
		if err := r.validateHistoryLimit(f.baseline); err != nil {
			return err
		}
	}
	if s != nil && (s.pageLocal && (!cisCellTolerances(s.centerTolerance, s.containmentTolerance, s.headerTolerance) || s.rowStartLeft != (cisBand{}) || s.wrapLeft != (cisBand{}) || s.bottom != (cisBand{}) || s.continuation != (cisBand{}) || s.wrapGap != 0) || !s.pageLocal && s.gaps != (cisBandSet{})) {
		return fmt.Errorf("invalid benchmark summary geometry")
	}
	if f != nil {
		if err := f.validateFieldPin(); err != nil {
			return err
		}
		if err := f.labelLines.validate(); err != nil {
			return err
		}
		if err := f.validateSubheads(); err != nil {
			return err
		}
		if s != nil && (f.compute != s.compute || f.database != s.database || f.storage != s.storage) ||
			f.usesComputeHeadings() && (f.azure || f.aiml || f.oci || f.compute && f.database || f.storage && (f.compute || f.database) || !f.validComputeBands(g, m)) {
			return fmt.Errorf("invalid benchmark Compute geometry")
		}
		if f.aiml && (f.azure || f.oci || s != nil && (!s.pageLocal || !(f.baseline < s.adjacentMinimum && s.adjacentMinimum < math.Inf(1))) || r != nil && (r.history != 0 || r.pages != 552 || r.historyTop != (cisBand{}) || r.historyColumns != (cisBandSet{}))) {
			return fmt.Errorf("invalid benchmark AI and ML geometry")
		}
		if !f.grid.valid() {
			return fmt.Errorf("invalid benchmark literal geometry")
		}
		if f.azureWords() && (f.aws || m == nil || !(f.azureBands.gapMin >= -g.lineOverlap && f.azureBands.gapMin <= f.azureBands.gapMax && f.azureBands.gapMax <= m.paragraphGap)) || !f.azureWords() && f.azureBands != (cisAzureBands{}) {
			return fmt.Errorf("invalid benchmark style geometry")
		}
		if f.mapping.pageLocal && !cisCellTolerances(f.mapping.centerTolerance, f.mapping.containmentTolerance, f.mapping.headerTolerance) || !f.mapping.validLocal(*f) || !utf8.ValidRune(f.mapping.mark) || !unicode.IsPrint(f.mapping.mark) || f.mapping.mark == ' ' {
			return fmt.Errorf("invalid benchmark mapping geometry")
		}
		for _, slot := range f.mapping.layoutColumns.active() {
			if slot.min != math.Trunc(slot.min) || slot.max != math.Trunc(slot.max) {
				return fmt.Errorf("invalid benchmark mapping geometry")
			}
		}
		if !f.tables.valid(0, func(t cisTableBand) bool {
			return t.page == 0 && !t.closed && !t.continued && t.vertical == (cisBand{}) && t.columns == (cisBandSet{}) && t.header == nil
		}) {
			return fmt.Errorf("invalid benchmark table set")
		}
		for _, table := range f.tables.active() {
			if table.page < 1 || len(table.header) < 2 {
				return fmt.Errorf("invalid benchmark auxiliary table")
			}
		}
		parents["text.mapping.columns[1]"] = f.mapping.columns.slots[1]
	}
	sets := make(map[string][]cisBand)
	invalid := func(field string) error {
		name, _, _ := strings.Cut(field, ".")
		switch {
		case field == "summary.yesHeader" || field == "summary.noHeader" || field == "header bands":
			return fmt.Errorf("invalid benchmark header bands")
		case name == "geometry" || field == "furniture":
			name = "page"
		case strings.HasPrefix(field, "text.mapping.") || strings.HasPrefix(field, "mapping "):
			name = "mapping"
		case strings.HasPrefix(field, "summary "):
			name = "summary"
		}
		return fmt.Errorf("invalid benchmark %s geometry", name)
	}
	for _, rel := range g.relations(m, f, s, r) {
		if rel.unset {
			continue
		}
		parent, ok := parents[rel.parent]
		if !ok || len(rel.bands) == 0 || !cisDisjoint(true, parent) {
			return invalid(rel.field)
		}
		for _, band := range rel.bands {
			if !cisDisjoint(true, band) || !parent.contains(band.min, band.max) {
				return invalid(rel.field)
			}
			if rel.set != "" {
				sets[rel.set] = append(sets[rel.set], band)
			}
		}
		if len(rel.bands) == 1 {
			parents[rel.field] = rel.bands[0]
		}
	}
	for set, bands := range sets {
		ordered := set != "styles" && set != "widths" && !strings.HasSuffix(set, " indentation")
		if !cisDisjoint(ordered, bands...) {
			return invalid(set)
		}
	}
	return nil
}
