package parse

import "strings"

const cisAzureCompute201SHA = "5c74bc72b6e4be26b07507c2756006f8326ab31ca6cebbd68d116545b3e73fb3"
const cisComputeMarkers = "380163ec41a4c01a52327c5dd19b88e74773bfa9de69b6ff2edf891c3509bdb2"
const cisComputeWide = "db45a1ed42d10de85414f4412f0ffb0d6cd17c92d136685a1f3b4f75b4752197"

func (f cisText) usesComputeHeadings() bool { return f.compute || f.database || f.storage }

func (f cisText) headingScan() []cisBand {
	if f.database {
		return cisDatabaseScan()
	}
	lower := 17.795399999999972
	if f.storage {
		lower = 17.7954
	}
	return []cisBand{{15.65459999999996, 15.654600000000073}, {17.763479999999994, 17.76348000000001}, {lower, 17.795400000000008}}
}

func (f cisText) headingWitnesses() []cisComputeWitness {
	if f.database {
		return cisDatabaseWitnesses()
	}
	if f.storage {
		return cisStorageWitnesses()
	}
	if f.compute {
		return cisComputeWitnesses()
	}
	return nil
}

func (f cisText) validComputeBands(g cisGeometry, m *cisMain) bool {
	scan := f.headingScan()
	if m == nil || m.heights.count != len(scan) {
		return false
	}
	for i, b := range m.heights.active() {
		if !scan[i].contains(b.min, b.max) {
			return false
		}
	}
	scan = append(scan, g.regionHeight, f.codeHeight, f.proseHeight, f.azureBands.large, f.azureBands.marker)
	return cisDisjoint(false, append(scan, f.azureBands.prose.active()...)...)
}

func cisComputeTitle(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\n' }), " ")
}

func cisAzureCompute201() cisProfile {
	return cisProfile{
		titleTokens: true,
		gridSHA:     "03c4ea71260e5752b2525d6c7a23239067844dfa1ace06febf74c72ffda427d2",
		geometry: cisGeometry{
			width:             612.0,
			height:            792.0,
			contentX:          cisBand{43.2, 540.184},
			contentY:          cisBand{54.06, 748.296},
			footerX:           cisBand{501.58, 540.184},
			footerY:           cisBand{759.015, 769.05},
			regionTop:         cisBand{54.9962, 57.0362},
			regionHeight:      cisBand{31.175399999999996, 31.175400000000003},
			regionLeft:        cisBand{72.024, 72.024},
			baselineTolerance: 0.33600000000001273,
			lineOverlap:       0.08799999999996544,
			headerY:           cisBand{0, 54.059999999999995},
		},
		main: cisMain{
			firstTop: cisBand{103.2962, 103.2962},
			top:      cisBand{54.3738, 54.6762},
			left:     cisBand{72.024, 72.024},
			heights: cisBandSet{count: 3, slots: [10]cisBand{
				{15.654600000000002, 15.654600000000002},
				{17.763479999999994, 17.76348000000001},
				{17.7954, 17.795400000000008},
			}},
			labelLeft:   cisBand{72.024, 72.024},
			labelHeight: cisBand{13.379999999999939, 13.38000000000011},
			labelWidths: cisBandSet{count: 10, slots: [10]cisBand{
				{116.136, 116.136},
				{70.10399999999998, 70.10399999999998},
				{58.09200000000001, 58.09200000000001},
				{42.768, 42.768},
				{34.620000000000005, 34.620000000000005},
				{76.12799999999999, 76.12799999999999},
				{80.148, 80.148},
				{68.74799999999999, 68.74799999999999},
				{132.036, 132.036},
				{76.69200000000001, 76.69200000000001},
			}},
			wrapGap:      3.2565199999999948,
			paragraphGap: 4.548000000000002,
		},
		summary: cisSummary{
			compute:              true,
			centerTolerance:      0.5190000000000055,
			containmentTolerance: 1.4880000000000564,
			headerTolerance:      0.0,
			pageLocal:            true,
			id:                   cisBand{76.224, 109.62},
			title:                cisBand{160.46, 469.868},
			yes:                  cisBand{480.58, 501.988},
			no:                   cisBand{515.86, 533.92},
			firstHeader:          cisBand{102.68, 146.78},
			header:               cisBand{56.1, 100.1},
			gaps: cisBandSet{count: 2, slots: [10]cisBand{
				{0.4199999999999591, 0.45000000000001705},
				{15.41599999999994, 17.610000000000014},
			}},
		},
		text: cisText{
			labelLines:  cisLabelLines{10.379999999999995, 9.900000000000006, "e051d644a72fe5982c6f80c94e70d7bfcb653ca748ffa768884dafb8498bd587"},
			proseHeight: cisBand{13.379999999999939, 13.38000000000011},
			codeHeight:  cisBand{9.188999999999965, 9.189000000000078},
			baseline:    2.6999999999999886,
			grid: cisSmallGrid{pitch: 5.4, origins: [3]cisGridOrigin{
				1: {83.424, cisResidual{-0.004000000000047521, 0.07600000000002183}, cisResidual{-0.004000000000019099, 0.07999999999998408}},
				2: {118.94, cisResidual{0, 1.0658141036401503e-14}, cisResidual{-2.842170943040401e-14, 5.329070518200751e-15}},
			}},
			margin: 0,
			mapping: cisMapping{
				centerTolerance:      0.14999999999997726,
				containmentTolerance: 0,
				headerTolerance:      0.060000000000172804,
				pageLocal:            true,
				mark:                 '●',
				gaps: cisBandSet{count: 2, slots: [10]cisBand{
					{0.25499999999999545, 0.5400000000000205},
					{8.48599999999999, 8.639999999999986},
				}},
				offsets: cisBandSet{count: 3, slots: [10]cisBand{
					{2, 2},
					{2, 2},
					{3, 3},
				}},
				columns: cisBandSet{count: 5, slots: [10]cisBand{
					{84.864, 134.232},
					{153.02, 420.301},
					{435.31, 458.302},
					{472.78, 495.652},
					{510.22, 532.972},
				}},
				layoutColumns: cisBandSet{count: 2, slots: [10]cisBand{
					{5, 7},
					{16, 87},
				}},
				splitTolerance:  4.237500000000068,
				adjacentMinimum: 5.159999999999968,
				headerHeight:    cisBand{13.379999999999939, 13.38000000000011},
				headerGap:       0.4500000000000455,
			},
			compute: true,
			azureBands: cisAzureBands{
				prose: cisBandSet{count: 2, slots: [10]cisBand{
					{10.034999999999968, 10.035000000000082},
					{13.355999999999995, 13.356000000000023},
				}},
				marker: cisBand{14.65199999999993, 14.652000000000044},
				large:  cisBand{12.251999999999953, 12.252000000000066},
				gapMin: -0.08799999999996544,
				gapMax: 4.548000000000002,
			},
		},
		regions: cisRegions{
			pages:    455,
			history:  447,
			contents: 3,
			overview: 7,
			intro:    [4]int{11, 12, 15, 16},
			introTop: cisBandSet{count: 4, slots: [10]cisBand{
				{54.5562, 54.5562},
				{54.5562, 54.5562},
				{54.5562, 54.5562},
				{54.5562, 54.5562},
			}},
			introHeight: cisBand{17.795400000000008, 17.795400000000008},
			secondTop:   cisBand{91.7162, 91.7162},
			historyTop:  cisBand{107.36, 107.36},
			historyColumns: cisBandSet{count: 3, slots: [10]cisBand{
				{95.064, 121.068},
				{153.5, 197.624},
				{340.63, 406.738},
			}},
			appendices: [8]int{428, 429, 432, 435, 438, 439, 442, 445},
			main:       17,
			summary:    420,
		},
	}
}
