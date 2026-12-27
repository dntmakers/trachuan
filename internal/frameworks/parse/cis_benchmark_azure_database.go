package parse

const cisAzureDatabase201SHA = "0129a2f2141ac0fb741b10a553699c73c8ba1805e83bd15d0e8c3e5703f05353"
const cisDatabaseMarkers = "11f2f7fc679c89cfc8c66846f43951292b97da11584b58fd9a28233ea5449a59"
const cisDatabaseWide = "cea7805e577ca6a6a02a689e6b5253f98804910b54333443cc79b64fd8f1cae6"

const cisDatabaseChecklistRight = 533.92

func cisAzureDatabase201() cisProfile {
	return cisProfile{
		titleTokens: true,
		gridSHA:     "a70dc150dd3400b289d1092d77782405f16d9641f07fc19f61935440238d4c43",
		geometry: cisGeometry{
			width:             612.0,
			height:            792.0,
			contentX:          cisBand{43.2, 540.184},
			contentY:          cisBand{54.06, 747.216},
			footerX:           cisBand{501.58, 540.184},
			footerY:           cisBand{759.015, 769.05},
			regionTop:         cisBand{54.9962, 57.0362},
			regionHeight:      cisBand{31.175399999999996, 31.175400000000003},
			regionLeft:        cisBand{72.024, 72.024},
			baselineTolerance: 0.3359999999999985,
			lineOverlap:       0,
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
			labelHeight: cisBand{13.379999999999967, 13.38000000000011},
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
			database:             true,
			centerTolerance:      0.5640000000000782,
			containmentTolerance: 1.608000000000061,
			headerTolerance:      0.0,
			pageLocal:            true,
			id:                   cisBand{76.224, 99.672},
			title:                cisBand{160.46, 470.54},
			yes:                  cisBand{480.58, 501.988},
			no:                   cisBand{515.86, 531.832},
			firstHeader:          cisBand{102.68, 146.78},
			header:               cisBand{56.1, 100.1},
			gaps: cisBandSet{count: 2, slots: [10]cisBand{
				{0.41599999999994, 0.4499999999999318},
				{15.416000000000054, 17.610000000000014},
			}},
		},
		text: cisText{
			labelLines:  cisLabelLines{10.379999999999995, 9.899999999999977, "3226e9e6f61940320961644ee1a2811c20e20245e836cc1707898820e50034f9"},
			proseHeight: cisBand{13.379999999999939, 13.38000000000011},
			codeHeight:  cisBand{9.188999999999965, 9.189000000000078},
			baseline:    2.6999999999999886,
			grid: cisSmallGrid{pitch: 5.4, origins: [3]cisGridOrigin{
				1: {83.424, cisResidual{-0.004000000000075943, 0.07600000000002183}, cisResidual{-0.004000000000047521, 0.07600000000002183}},
			}},
			margin: 0,
			mapping: cisMapping{
				centerTolerance:      0.14999999999997726,
				containmentTolerance: 0,
				headerTolerance:      0.07000000000005002,
				pageLocal:            true,
				mark:                 '●',
				gaps: cisBandSet{count: 2, slots: [10]cisBand{
					{0.25499999999996703, 0.5450000000000159},
					{8.489999999999952, 8.629999999999995},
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
				adjacentMinimum: 5.158000000000129,
				headerHeight:    cisBand{13.379999999999939, 13.380000000000052},
				headerGap:       0.4399999999999977,
			},
			database: true,
			azureBands: cisAzureBands{
				prose: cisBandSet{count: 2, slots: [10]cisBand{
					{10.034999999999968, 10.035000000000082},
					{13.355999999999995, 13.355999999999995},
				}},
				marker: cisBand{14.65199999999993, 14.652000000000044},
				large:  cisBand{12.251999999999953, 12.252000000000066},
				gapMin: 1.1639999999999873,
				gapMax: 4.283999999999992,
			},
		},
		regions: cisRegions{
			pages:    220,
			history:  216,
			contents: 3,
			overview: 6,
			intro:    [4]int{10, 11, 14, 15},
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
				{96.504, 122.508},
				{154.94, 199.064},
				{340.63, 406.738},
			}},
			appendices: [8]int{201, 202, 205, 208, 209, 210, 212, 215},
			main:       16,
			summary:    196,
		},
	}
}
