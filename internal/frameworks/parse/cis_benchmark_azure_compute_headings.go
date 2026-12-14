package parse

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type cisComputeWitness struct {
	owner                             string
	page, layout, block, previousLine int
	box, previous, following          pciBox
}

func cisComputeWitnesses() []cisComputeWitness {
	return []cisComputeWitness{
		{"2", 24, 11, 4, 1, pciBox{72.024, 239.9438, 251.04804, 255.5984}, pciBox{72.024, 193.52, 330.886, 206.9}, pciBox{72.024, 266.39, 189.476, 279.77}},
		{"3", 319, 12, 4, 1, pciBox{72.024, 255.6638, 346.6464, 271.3184}, pciBox{72.024, 209.24, 330.886, 222.62}, pciBox{72.024, 281.99, 189.476, 295.37}},
		{"4", 329, 11, 4, 1, pciBox{72.024, 239.9438, 289.8546, 255.5984}, pciBox{72.024, 193.52, 330.886, 206.9}, pciBox{72.024, 266.39, 277.586, 279.77}},
		{"5", 332, 20, 6, 1, pciBox{72.024, 397.2638, 314.73348, 412.9184}, pciBox{72.024, 350.87, 330.886, 364.25}, pciBox{72.024, 423.61, 189.476, 436.99}},
		{"5", 332, 29, 11, 0, pciBox{72.024, 524.3062, 302.9652, 542.1016}, pciBox{93.384, 497.29, 493.732, 511.942}, pciBox{72.024, 553.21, 183.476, 566.59}},
		{"6", 333, 16, 4, 1, pciBox{72.024, 313.2638, 279.70368, 328.9184}, pciBox{72.024, 266.87, 330.886, 280.25}, pciBox{72.024, 339.59, 189.476, 352.97}},
		{"7", 334, 13, 4, 1, pciBox{72.024, 239.9438, 343.51548, 255.5984}, pciBox{72.024, 193.52, 355.452, 206.9}, pciBox{72.024, 266.39, 189.476, 279.77}},
		{"8", 335, 20, 6, 1, pciBox{72.024, 397.2638, 274.2702, 412.9184}, pciBox{72.024, 350.87, 330.886, 364.25}, pciBox{72.024, 423.61, 189.476, 436.99}},
		{"9", 336, 20, 6, 1, pciBox{72.024, 397.2638, 308.58396, 412.9184}, pciBox{72.024, 350.87, 330.886, 364.25}, pciBox{72.024, 423.61, 189.476, 436.99}},
		{"10", 337, 14, 4, 3, pciBox{72.024, 257.5838, 359.09988, 273.2384}, pciBox{72.024, 211.16, 270.44, 224.54}, pciBox{72.024, 283.91, 189.476, 297.29}},
		{"11", 338, 26, 7, 1, pciBox{72.024, 499.4038, 296.08836, 515.0584}, pciBox{72.024, 453.01, 330.886, 466.39}, pciBox{72.024, 525.85, 189.476, 539.23}},
		{"12", 339, 13, 4, 1, pciBox{72.024, 239.9438, 315.50568, 255.5984}, pciBox{72.024, 193.52, 302.112, 206.9}, pciBox{72.024, 266.39, 189.476, 279.77}},
		{"13", 340, 20, 6, 1, pciBox{72.024, 397.2638, 330.24768, 412.9184}, pciBox{72.024, 350.87, 330.886, 364.25}, pciBox{72.024, 423.61, 189.476, 436.99}},
		{"14", 341, 20, 6, 1, pciBox{72.024, 397.2638, 325.54428, 412.9184}, pciBox{72.024, 350.87, 330.886, 364.25}, pciBox{72.024, 423.61, 189.476, 436.99}},
		{"15", 342, 11, 4, 1, pciBox{72.024, 239.9438, 208.914, 255.5984}, pciBox{72.024, 193.52, 330.886, 206.9}, pciBox{72.024, 266.39, 189.476, 279.77}},
		{"16", 371, 26, 7, 2, pciBox{72.024, 438.5638, 322.45548, 454.2184}, pciBox{72.024, 392.15, 350.04, 405.53}, pciBox{72.024, 465.01, 189.476, 478.39}},
		{"17", 372, 12, 4, 2, pciBox{72.024, 228.0338, 425.28444, 243.6884}, pciBox{72.024, 181.64, 240.048, 195.02}, pciBox{72.024, 254.51, 189.476, 267.89}},
		{"18", 373, 29, 9, 1, pciBox{72.024, 533.0038, 280.56012, 548.6584}, pciBox{72.024, 486.61, 330.886, 499.99}, pciBox{72.024, 559.45, 189.476, 572.83}},
		{"19", 374, 20, 6, 1, pciBox{72.024, 397.2638, 347.46072, 412.9184}, pciBox{72.024, 350.87, 330.886, 364.25}, pciBox{72.024, 423.61, 189.476, 436.99}},
		{"20", 375, 11, 4, 1, pciBox{72.024, 239.9438, 281.38848, 255.5984}, pciBox{72.024, 193.52, 330.886, 206.9}, pciBox{72.024, 266.39, 189.476, 279.77}},
	}
}

func (w cisComputeWitness) midpage() bool { return w.page == 332 && w.layout == 29 }

func cisComputeIsolated(l cisLine, block int, box pciBox) bool {
	if l.pciBox != box || l.block != block || l.index != 0 || l.joined || len(l.fragments) != 1 || l.fragments[0] != (cisFragment{block, 0, 1, len(l.words)}) || len(l.words) < 2 {
		return false
	}
	for _, word := range l.words {
		if word.ymin != box.ymin || word.ymax != box.ymax {
			return false
		}
	}
	return l.words[0].xmin == box.xmin && l.words[len(l.words)-1].xmax == box.xmax
}

func (f cisText) headingWitnesses() []cisComputeWitness {
	if f.storage {
		return cisStorageWitnesses()
	}
	if f.compute {
		return cisComputeWitnesses()
	}
	return nil
}

func (f cisText) witnessedHeading(l cisLine, m cisMain, s cisStyle) (cisStyle, error) {
	invalid := func() (cisStyle, error) { return cisStyle{}, fmt.Errorf("invalid benchmark heading evidence") }
	if !cisAzureTokens(l) {
		return invalid()
	}
	for i, w := range f.headingWitnesses() {
		if l.page != w.page || l.layout.physical != w.layout {
			continue
		}
		if !cisComputeIsolated(l, w.block, w.box) || strings.Contains(l.text, "(Manual)") || strings.Contains(l.text, "(Automated)") || strings.HasSuffix(l.text, ":") || cisListItem(l.text) {
			return invalid()
		}
		s.computeWitness = i + 1
		if w.midpage() {
			if s.heading != 2 || l.words[0].Text != "6" || l.layout.blanks != 1 {
				return invalid()
			}
		} else {
			r, _ := utf8.DecodeRuneInString(l.words[0].Text)
			if s.heading != 0 || unicode.IsNumber(r) || l.layout.blanks != 3 {
				return invalid()
			}
			s.kind = cisProse
		}
		return s, nil
	}
	block := 0
	if l.page == 17 {
		block = 1
	}
	if m.heights.slots[s.heading].position(l, cisHeight) != cisInside || l.joined || l.block != block {
		return invalid()
	}
	if f.compute && l.index == 0 && (l.page == 332 || l.page == 334) {
		id, box := "5", pciBox{72.024, 54.5562, 250.5366, 72.3516}
		if l.page == 334 {
			id, box = "7", pciBox{72.024, 54.5562, 375.91176, 72.3516}
		}
		if l.layout.physical != 0 || l.layout.blanks != 0 || !cisComputeIsolated(l, 0, box) || l.words[0].Text != id {
			return invalid()
		}
	}
	return s, nil
}

func cisComputeSequence(headings []cisBodyHeading, i int) bool {
	if i < 1 || i+1 >= len(headings) {
		return false
	}
	for j, id := range [...]string{"5", "6", "7"} {
		h := headings[i-1+j]
		if h.ID != id || h.Page != [3]int{332, 332, 334}[j] || h.Assessment != "" || h.Profile {
			return false
		}
	}
	return true
}
