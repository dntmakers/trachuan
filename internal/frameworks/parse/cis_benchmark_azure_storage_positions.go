package parse

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func cisStorageCell(block, index int, box pciBox) cisAzureBox {
	return cisAzureBox{block: block, index: index, box: box}
}

func cisStoragePositions() []cisAzurePosition {
	positions := []cisAzurePosition{
		{cisStorageVersion, 56, 31, []cisAzureBox{cisStorageCell(16, 0, pciBox{103.22, 508.57, 115.892, 521.95}), cisStorageCell(18, 0, pciBox{153.02, 503.17, 288.392, 516.55})}},
		{cisStorageProse, 79, 34, []cisAzureBox{cisStorageCell(18, 0, pciBox{72.024, 592.96, 489.276, 606.34})}},
		{cisStorageColon, 79, 35, []cisAzureBox{cisStorageCell(18, 1, pciBox{72.024, 608.68, 204.06, 622.06})}},
		{cisStorageNumbered, 89, 15, []cisAzureBox{cisStorageCell(11, 0, pciBox{93.384, 339.59, 110.16, 352.97}), cisStorageCell(11, 1, pciBox{128.66, 339.59, 498.670008, 352.97})}},
		{cisStorageLargeWrap, 89, 16, []cisAzureBox{cisStorageCell(11, 2, pciBox{107.42, 355.334, 240.386, 367.586})}},
		{cisStorageNumbered, 154, 17, []cisAzureBox{cisStorageCell(1, 16, pciBox{93.384, 334.91, 110.16, 348.29}), cisStorageCell(1, 17, pciBox{128.66, 334.91, 283.406, 348.29})}},
		{cisStorageNumbered, 154, 18, []cisAzureBox{cisStorageCell(1, 18, pciBox{93.384, 352.67, 110.16, 366.05}), cisStorageCell(1, 19, pciBox{128.66, 352.67, 264.122, 366.05})}},
		{cisStorageVersion, 158, 24, []cisAzureBox{cisStorageCell(15, 0, pciBox{103.22, 384.35, 115.892, 397.73}), cisStorageCell(17, 0, pciBox{153.02, 378.95, 288.392, 392.33})}},
		{cisStorageNumbered, 218, 21, []cisAzureBox{cisStorageCell(10, 0, pciBox{93.384, 419.89, 110.16, 433.27}), cisStorageCell(10, 1, pciBox{128.66, 419.89, 524.008, 433.27})}},
		{cisStorageContinuation, 218, 22, []cisAzureBox{cisStorageCell(10, 2, pciBox{107.42, 434.77, 519.872, 448.15})}},
		{cisStorageBullet, 289, 30, []cisAzureBox{cisStorageCell(11, 0, pciBox{93.384, 543.73, 463.714, 558.382})}},
		{cisStorageHyphen, 299, 37, []cisAzureBox{cisStorageCell(54, 0, pciBox{161.42, 577.84, 420.346, 591.22})}},
		{cisStorageHyphen, 302, 37, []cisAzureBox{cisStorageCell(54, 0, pciBox{161.42, 577.84, 420.346, 591.22})}},
		{cisStorageHyphen, 305, 17, []cisAzureBox{cisStorageCell(22, 0, pciBox{161.42, 330.23, 439.906, 343.61})}},
		{cisStorageHyphen, 310, 23, []cisAzureBox{cisStorageCell(30, 0, pciBox{161.42, 397.91, 420.346, 411.29})}},
		{cisStorageHyphen, 313, 31, []cisAzureBox{cisStorageCell(46, 0, pciBox{161.42, 510.13, 439.906, 523.51})}},

		{cisAzureHistoryOpener, 315, 0, []cisAzureBox{cisStorageCell(0, 0, pciBox{72.024, 55.1162, 423.45324, 86.2916})}},
		{cisAzureHistoryHeader, 315, 1, []cisAzureBox{cisStorageCell(1, 0, pciBox{96.504, 107.36, 122.508, 120.74}), cisStorageCell(2, 0, pciBox{154.94, 107.36, 199.064, 120.74}), cisStorageCell(3, 0, pciBox{340.63, 107.36, 406.738, 120.74})}},
		{cisAzureHistoryHeader, 316, 0, []cisAzureBox{cisStorageCell(0, 0, pciBox{96.504, 60.66, 122.508, 74.04}), cisStorageCell(1, 0, pciBox{154.94, 60.66, 199.064, 74.04}), cisStorageCell(2, 0, pciBox{340.63, 60.66, 406.738, 74.04})}},
		{cisAzureHistoryHeader, 317, 0, []cisAzureBox{cisStorageCell(0, 0, pciBox{96.504, 60.66, 122.508, 74.04}), cisStorageCell(1, 0, pciBox{154.94, 60.66, 199.064, 74.04}), cisStorageCell(2, 0, pciBox{340.63, 60.66, 406.738, 74.04})}},
		{cisAzureHistoryHeader, 318, 0, []cisAzureBox{cisStorageCell(0, 0, pciBox{96.504, 60.66, 122.508, 74.04}), cisStorageCell(10, 0, pciBox{154.94, 60.66, 199.064, 74.04}), cisStorageCell(11, 0, pciBox{340.63, 60.66, 406.738, 74.04})}},
		{cisAzureHistoryHeader, 319, 0, []cisAzureBox{cisStorageCell(0, 0, pciBox{96.504, 60.66, 122.508, 74.04}), cisStorageCell(1, 0, pciBox{154.94, 60.66, 199.064, 74.04}), cisStorageCell(2, 0, pciBox{340.63, 60.66, 406.738, 74.04})}},
		{cisStorageHistoryEnd, 315, 48, []cisAzureBox{cisStorageCell(35, 1, pciBox{212.45, 724.236, 289.226, 737.616})}},
		{cisStorageHistoryEnd, 316, 48, []cisAzureBox{cisStorageCell(22, 2, pciBox{212.45, 707.316, 289.226, 720.696})}},
		{cisStorageHistoryEnd, 317, 42, []cisAzureBox{cisStorageCell(24, 2, pciBox{212.45, 707.796, 397.13, 721.176})}},
		{cisStorageHistoryEnd, 318, 46, []cisAzureBox{cisStorageCell(29, 3, pciBox{212.45, 707.316, 289.226, 720.696})}},
		{cisStorageHistoryEnd, 319, 32, []cisAzureBox{cisStorageCell(20, 2, pciBox{212.45, 565.45, 331.178, 578.83})}},
	}
	positions = append(positions, cisStorageAppendixPositions()...)
	positions = cisAzureSubheads(positions, cisStorageWitnesses(), cisStorageSubhead, cisStorageNeighbor)
	return positions
}

func cisStorageAppendixPositions() []cisAzurePosition {
	positions := []cisAzurePosition{
		{cisStorageAppendixEnd, 297, 51, []cisAzureBox{cisStorageCell(70, 1, pciBox{161.42, 726.996, 425.588, 740.376})}},
		{cisStorageAppendixEnd, 298, 15, []cisAzureBox{cisStorageCell(20, 0, pciBox{77.184, 248.03, 100.608, 261.41}), cisStorageCell(21, 0, pciBox{161.42, 248.03, 430.688, 261.41}), cisStorageCell(22, 0, pciBox{485.98, 246.542, 496.312, 262.01}), cisStorageCell(23, 0, pciBox{518.62, 246.542, 528.952, 262.01})}},
		{cisStorageAppendixEnd, 299, 48, []cisAzureBox{cisStorageCell(66, 2, pciBox{161.42, 706.956, 278.84, 720.336})}},
		{cisStorageAppendixEnd, 300, 57, []cisAzureBox{cisStorageCell(76, 0, pciBox{77.184, 721.956, 100.608, 735.336}), cisStorageCell(77, 0, pciBox{161.42, 721.956, 456.764, 735.336}), cisStorageCell(78, 0, pciBox{485.98, 720.468, 496.312, 735.936}), cisStorageCell(79, 0, pciBox{518.62, 720.468, 528.952, 735.936})}},
		{cisStorageAppendixEnd, 301, 16, []cisAzureBox{cisStorageCell(24, 0, pciBox{77.184, 270.35, 100.608, 283.73}), cisStorageCell(25, 0, pciBox{161.42, 270.35, 430.688, 283.73}), cisStorageCell(26, 0, pciBox{485.98, 268.862, 496.312, 284.33}), cisStorageCell(27, 0, pciBox{518.62, 268.862, 528.952, 284.33})}},
		{cisStorageAppendixEnd, 302, 48, []cisAzureBox{cisStorageCell(66, 2, pciBox{161.42, 706.956, 278.84, 720.336})}},
		{cisStorageAppendixEnd, 303, 57, []cisAzureBox{cisStorageCell(76, 0, pciBox{77.184, 721.956, 100.608, 735.336}), cisStorageCell(77, 0, pciBox{161.42, 721.956, 456.764, 735.336}), cisStorageCell(78, 0, pciBox{485.98, 720.468, 496.312, 735.936}), cisStorageCell(79, 0, pciBox{518.62, 720.468, 528.952, 735.936})}},
		{cisStorageAppendixEnd, 304, 25, []cisAzureBox{cisStorageCell(36, 0, pciBox{77.184, 371.87, 100.608, 385.25}), cisStorageCell(37, 0, pciBox{161.42, 371.87, 430.688, 385.25}), cisStorageCell(38, 0, pciBox{485.98, 370.382, 496.312, 385.85}), cisStorageCell(39, 0, pciBox{518.62, 370.382, 528.952, 385.85})}},
		{cisStorageAppendixEnd, 305, 52, []cisAzureBox{cisStorageCell(66, 2, pciBox{161.42, 730.236, 246.788, 743.616})}},
		{cisStorageAppendixEnd, 306, 14, []cisAzureBox{cisStorageCell(17, 1, pciBox{161.42, 226.88, 236.156, 240.26})}},
		{cisStorageAppendixEnd, 307, 41, []cisAzureBox{cisStorageCell(53, 0, pciBox{77.184, 602.2, 100.608, 615.58}), cisStorageCell(54, 0, pciBox{161.42, 602.2, 430.688, 615.58}), cisStorageCell(55, 0, pciBox{485.98, 600.712, 496.312, 616.18}), cisStorageCell(56, 0, pciBox{518.62, 600.712, 528.952, 616.18})}},
		{cisStorageAppendixEnd, 308, 52, []cisAzureBox{cisStorageCell(66, 1, pciBox{161.42, 730.236, 352.04, 743.616})}},
		{cisStorageAppendixEnd, 309, 34, []cisAzureBox{cisStorageCell(48, 0, pciBox{77.184, 473.41, 100.608, 486.79}), cisStorageCell(49, 0, pciBox{161.42, 473.41, 430.688, 486.79}), cisStorageCell(50, 0, pciBox{485.98, 471.922, 496.312, 487.39}), cisStorageCell(51, 0, pciBox{518.62, 471.922, 528.952, 487.39})}},
		{cisStorageAppendixEnd, 310, 52, []cisAzureBox{cisStorageCell(66, 1, pciBox{161.42, 730.236, 312.212, 743.616})}},
		{cisStorageAppendixEnd, 311, 57, []cisAzureBox{cisStorageCell(77, 1, pciBox{161.42, 723.036, 328.088, 736.416})}},
		{cisStorageAppendixEnd, 312, 6, []cisAzureBox{cisStorageCell(8, 0, pciBox{77.184, 146.48, 100.608, 159.86}), cisStorageCell(9, 0, pciBox{161.42, 146.48, 430.688, 159.86}), cisStorageCell(10, 0, pciBox{485.98, 144.992, 496.312, 160.46}), cisStorageCell(11, 0, pciBox{518.62, 144.992, 528.952, 160.46})}},
		{cisStorageAppendixEnd, 313, 51, []cisAzureBox{cisStorageCell(70, 1, pciBox{161.42, 726.996, 295.448, 740.376})}},
		{cisStorageAppendixEnd, 314, 30, []cisAzureBox{cisStorageCell(41, 1, pciBox{161.42, 432.25, 236.156, 445.63})}},
	}
	for page := 297; page <= 314; page++ {
		offset := cisStorageAppendixOffset(page)
		if offset != 0 {
			opener := [2][]cisAzureBox{
				{cisStorageCell(0, 0, pciBox{72.024, 55.1162, 485.66424, 86.2916})},
				{cisStorageCell(0, 1, pciBox{72.024, 91.7162, 435.89544, 122.8916})},
			}
			if page == 305 || page == 313 {
				opener = [2][]cisAzureBox{
					{cisStorageCell(0, 0, pciBox{72.024, 55.1162, 424.96308, 86.2916})},
					{cisStorageCell(0, 1, pciBox{72.024, 91.7162, 474.7878, 122.8916})},
				}
			}
			for i, parts := range opener {
				positions = append(positions, cisAzurePosition{cisStorageAppendixOpener, page, i, parts})
			}
		}
		header := [3][]cisAzureBox{
			{cisStorageCell(1, 0, pciBox{498.22, 57.66, 516.952, 71.04})},
			{cisStorageCell(0, 0, pciBox{223.13, 74.6, 323.918, 87.98}), cisStorageCell(1, 1, pciBox{481.18, 71.48, 533.92, 84.86})},
			{cisStorageCell(2, 0, pciBox{480.46, 91.52, 501.868, 104.9}), cisStorageCell(3, 0, pciBox{515.86, 91.52, 531.832, 104.9})},
		}
		if offset != 0 {
			header = [3][]cisAzureBox{
				{cisStorageCell(2, 0, pciBox{498.22, 140.96, 516.952, 154.34})},
				{cisStorageCell(1, 0, pciBox{223.13, 157.88, 323.918, 171.26}), cisStorageCell(2, 1, pciBox{481.18, 154.76, 533.92, 168.14})},
				{cisStorageCell(3, 0, pciBox{480.46, 174.8, 501.868, 188.18}), cisStorageCell(4, 0, pciBox{515.86, 174.8, 531.832, 188.18})},
			}
		}
		for i, parts := range header {
			positions = append(positions, cisAzurePosition{cisStorageAppendixHeader, page, offset + i, parts})
		}
	}
	return positions
}

func cisStorageAppendixOffset(page int) int {
	starts := cisAzureStorage201().regions.appendices
	if slices.Contains(starts[:], page) {
		return 2
	}
	return 0
}

func cisStorageAppendixLabel(page, layout int) string {
	for _, a := range cisAzureStorage201().regions.anchors() {
		if a.page == page {
			if layout == 0 {
				return a.label
			}
			return a.second
		}
	}
	return ""
}

func (r cisAzureRole) storageRole(l cisLine) bool {
	first := l.words[0].Text
	last := l.words[len(l.words)-1].Text
	prose := l.kind == cisProse && !l.list && !cisListItem(l.text) && !l.style.marker
	switch r {
	case cisStorageProse, cisStorageColon:
		return prose && l.style.proportional && strings.HasSuffix(last, ":") == (r == cisStorageColon)
	case cisStorageNumbered:
		return l.fragments[0].words == 1 && cisAzureNumbered(l)
	case cisStorageLargeWrap:
		return prose && l.style.wrap
	case cisStorageContinuation:
		return prose && l.style.proportional
	case cisStorageVersion:
		return l.kind == cisMappingRow && l.role == cisRowCell && l.layout.overOrdinary && first == "v7" && l.mappingCell != nil && l.mappingCell.values[0] == first && l.mappingCell.values[1] != ""
	case cisStorageBullet:
		return l.kind == cisProse && l.list && l.style.marker && first == "•"
	case cisStorageHyphen:
		return strings.HasSuffix(last, "-")
	case cisStorageAppendixOpener:
		return l.text == cisStorageAppendixLabel(l.page, l.layout.physical)
	case cisStorageAppendixHeader:
		index := l.layout.physical - cisStorageAppendixOffset(l.page)
		labels := cisStorageAppendixLabels()
		return index >= 0 && index < len(labels) && l.text == labels[index]
	case cisStorageAppendixEnd:
		return !l.joined || len(l.fragments) == 4 && cisCitation(first) && last == "☐" && l.words[len(l.words)-2].Text == "☐"
	case cisStorageHistoryEnd:
		return !l.joined

	case cisStorageSubhead:
		initial, _ := utf8.DecodeRuneInString(first)
		return prose && l.style.computeWitness != 0 && len(l.words) > 1 && !unicode.IsNumber(initial)
	case cisStorageNeighbor:
		return prose && l.style.proportional && !l.style.inline
	}
	return false
}

func cisStorageCoordinates(pages [][]cisLine, in PDFInputs) bool {
	if len(in.Layout) != len(pages) {
		return false
	}
	for i, raw := range in.Layout {
		if !cisStorageBlanks(i+1, raw) {
			return false
		}
	}
	return cisAzureCoordinates(pages, in, cisStoragePositions(), 315)
}

func cisStorageBlanks(page int, raw string) bool {
	if page >= 297 {
		return cisAzureEmptyBlanks(raw)
	}
	return cisAzureSubheadBlanks(page, raw, cisStorageWitnesses())
}
