package parse

const cisAzureFoundations700SHA = "3d6cdb6cfa291d59bb7cd2bb73ef4cd04c9549811d1802a87b64d9081551b8c1"
const cisAzureMarkers = "99dd22771d5f94c70d394c1d33c4233aad67b9d31fbb86ad4bbd9d1e6ba91093"
const cisAzureWide = "f6d485a44087df4c373a8d9916680bde08eb9f280af6b78b9cf4ac4d2af02009"

func cisAzureLiterals() []cisAzureLiteral {
	return []cisAzureLiteral{
		{29, 7, 4, 8, 0, 0, 1},
		{30, 7, 4, 5, 0, 0, 1},
		{31, 7, 4, 5, 0, 0, 1},
		{32, 7, 3, 5, 0, 1, 1},
		{47, 7, 3, 5, 0, 1, 1},
		{603, 7, 4, 5, 0, 0, 1},
		{610, 7, 4, 5, 0, 0, 1},
	}
}

func cisAzureLargeGrid() cisAzureGrid {
	return cisAzureGrid{
		pitch:  7.2,
		origin: 72.024,
		left:   0.046001000000004844,
		width:  5.000000014021566e-06,
		tail:   3.1740000000000137,
	}
}

func cisAzureFoundations700() cisProfile {
	return cisProfile{
		gridSHA: "5045e5664cfb86482fc0ad8f1cb014899c7b9a7e5b310db63c5878a3e16f27f8",
		geometry: cisGeometry{
			width:             612.0,
			height:            792.0,
			contentX:          cisBand{43.2, 540.256},
			contentY:          cisBand{54.06, 748.776},
			footerX:           cisBand{501.58, 540.184},
			footerY:           cisBand{759.015, 769.05},
			regionTop:         cisBand{54.9962, 57.0362},
			regionHeight:      cisBand{31.175399999999996, 31.175400000000003},
			regionLeft:        cisBand{72.024, 72.024},
			baselineTolerance: 0.33600000000001273,
			lineOverlap:       0.036000000000001364,
			headerY:           cisBand{0, 54.059999999999995},
		},
		main: cisMain{
			firstTop: cisBand{103.2962, 103.2962},
			top:      cisBand{54.3738, 54.6762},
			left:     cisBand{72.024, 72.024},
			heights: cisBandSet{count: 4, slots: [10]cisBand{
				{14.450400000000002, 14.450400000000002},
				{15.654600000000002, 15.654600000000002},
				{17.763479999999994, 17.76348000000001},
				{17.7954, 17.795400000000008},
			}},
			labelLeft:   cisBand{72.024, 72.024},
			labelHeight: cisBand{13.379999999999967, 13.380000000000052},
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
			wrapGap:      3.3565200000000033,
			paragraphGap: 4.548000000000002,
		},
		summary: cisSummary{
			centerTolerance:      0.5190000000000055,
			containmentTolerance: 1.4879999999999995,
			headerTolerance:      0.0,
			pageLocal:            true,
			id:                   cisBand{76.224, 119.58},
			title:                cisBand{160.46, 473.06},
			yes:                  cisBand{480.58, 501.988},
			no:                   cisBand{515.86, 533.92},
			firstHeader:          cisBand{102.68, 146.78},
			header:               cisBand{56.1, 100.1},
			gaps: cisBandSet{count: 2, slots: [10]cisBand{
				{0.2999999999999545, 0.4500000000000455},
				{15.41599999999994, 16.649999999999977},
			}},
		},
		text: cisText{
			labelLines:  cisLabelLines{10.5, 9.900000000000006, "d0fc9957bf75de69a9d3dbc590abc556b9b2117e2812cfbd864cee486ff93f51"},
			proseHeight: cisBand{13.379999999999939, 13.38000000000011},
			codeHeight:  cisBand{9.188999999999965, 9.189000000000078},
			baseline:    2.6999999999999886,
			grid: cisSmallGrid{pitch: 5.4, origins: [3]cisGridOrigin{
				1: {83.424, cisResidual{-0.004000000000075943, 0.07600000000002183}, cisResidual{-0.004000000000047521, 0.07999999999998408}},
				2: {118.94, cisResidual{-5.684341886080802e-14, 0.07999999999998408}, cisResidual{-4.973799150320701e-14, 0.0800000000000054}},
			}},
			margin: 0,
			mapping: cisMapping{
				centerTolerance:      0.15000000000009095,
				containmentTolerance: 0,
				headerTolerance:      0.07500000000004547,
				pageLocal:            true,
				mark:                 '●',
				gaps: cisBandSet{count: 2, slots: [10]cisBand{
					{0.25099999999997635, 0.55499999999995},
					{8.48599999999999, 8.6400000000001},
				}},
				offsets: cisBandSet{count: 3, slots: [10]cisBand{
					{2, 2},
					{2, 2},
					{3, 3},
				}},
				columns: cisBandSet{count: 5, slots: [10]cisBand{
					{84.864, 134.232},
					{153.02, 421.867},
					{435.31, 458.302},
					{472.78, 495.652},
					{510.22, 532.972},
				}},
				layoutColumns: cisBandSet{count: 2, slots: [10]cisBand{
					{5, 9},
					{16, 89},
				}},
				splitTolerance:  4.237500000000068,
				adjacentMinimum: 5.158000000000129,
				headerHeight:    cisBand{13.379999999999939, 13.38000000000011},
				headerGap:       0.4500000000000455,
				singleTolerance: 4.177500000000009,
			},
			azure: true,
			azureBands: cisAzureBands{
				prose: cisBandSet{count: 2, slots: [10]cisBand{
					{10.034999999999968, 10.035000000000082},
					{13.355999999999995, 13.356000000000023},
				}},
				marker: cisBand{14.65199999999993, 14.652000000000044},
				large:  cisBand{12.251999999999953, 12.252000000000066},
				gapMin: -0.036000000000001364,
				gapMax: 4.548000000000002,
			},
		},
		regions: cisRegions{
			pages:    696,
			history:  680,
			contents: 3,
			overview: 8,
			intro:    [4]int{12, 13, 16, 17},
			introTop: cisBandSet{count: 4, slots: [10]cisBand{
				{54.5562, 54.5562},
				{54.5562, 54.5562},
				{54.5562, 54.5562},
				{54.5562, 54.5562},
			}},
			introHeight: cisBand{17.795400000000008, 17.795400000000008},
			secondTop:   cisBand{91.7162, 91.7162},
			historyTop:  cisBand{111.08, 111.08},
			historyColumns: cisBandSet{count: 3, slots: [10]cisBand{
				{97.464, 123.468},
				{160.1, 204.224},
				{345.07, 411.178},
			}},
			appendices: [8]int{651, 653, 658, 664, 666, 667, 672, 677},
			main:       18,
			summary:    639,
		},
	}
}
