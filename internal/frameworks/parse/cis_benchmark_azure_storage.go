package parse

const cisAzureStorage201SHA = "b7c17f7cd3f5b9b9a302c1c517804d72c0bfd298bf21c56a9fadac040384bfc2"
const cisStorageMarkers = "802167a85436b11f4dbbf9be1eb5e071c2db15d07ddea0a9d019b773ed5c43cd"
const cisStorageWide = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func cisAzureStorage201() cisProfile {
	return cisProfile{
		gridSHA: "123ff9acb78db4d4bd7dea52e8503c8391327aef0aa876588020c0f676280f7d",
		geometry: cisGeometry{
			width:             612.0,
			height:            792.0,
			contentX:          cisBand{72.024, 540.184},
			contentY:          cisBand{54.255, 747.936},
			footerX:           cisBand{501.58, 540.184},
			footerY:           cisBand{759.015, 769.05},
			regionTop:         cisBand{54.9962, 57.0362},
			regionHeight:      cisBand{31.175399999999996, 31.175400000000003},
			regionLeft:        cisBand{72.024, 72.024},
			baselineTolerance: 0.33600000000001273,
			lineOverlap:       0,
			headerY:           cisBand{0, 54.254999999999995},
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
			wrapGap:      3.3565200000000033,
			paragraphGap: 4.314000000000078,
		},
		summary: cisSummary{
			storage:              true,
			centerTolerance:      0.5190000000000055,
			containmentTolerance: 0,
			headerTolerance:      0.0,
			pageLocal:            true,
			id:                   cisBand{76.224, 109.608},
			title:                cisBand{160.46, 470.156},
			yes:                  cisBand{480.58, 501.988},
			no:                   cisBand{515.86, 533.92},
			firstHeader:          cisBand{102.68, 146.78},
			header:               cisBand{56.1, 100.1},
			gaps: cisBandSet{count: 2, slots: [10]cisBand{
				{0.30000000000001137, 0.4500000000000455},
				{15.416000000000054, 15.57000000000005},
			}},
		},
		text: cisText{
			proseHeight: cisBand{13.379999999999939, 13.38000000000011},
			codeHeight:  cisBand{9.188999999999965, 9.189000000000078},
			baseline:    2.6999999999999886,
			grid: cisSmallGrid{pitch: 5.4, origins: [3]cisGridOrigin{
				1: {83.424, cisResidual{-0.004000000000075943, 0.07600000000002183}, cisResidual{-0.004000000000047521, 0.07999999999998408}},
			}},
			margin: 0,
			mapping: cisMapping{
				centerTolerance:      0.14999999999997726,
				containmentTolerance: 0,
				headerTolerance:      0.07499999999998863,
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
				splitTolerance:  4.237500000000011,
				singleTolerance: 2.7000000000000455,
				adjacentMinimum: 5.158000000000129,
				headerHeight:    cisBand{13.379999999999995, 13.380000000000052},
				headerGap:       0.44999999999998863,
			},
			storage: true,
			azureBands: cisAzureBands{
				prose: cisBandSet{count: 2, slots: [10]cisBand{
					{10.034999999999968, 10.035000000000082},
					{13.356000000000023, 13.356000000000023},
				}},
				marker: cisBand{14.65199999999993, 14.652000000000044},
				large:  cisBand{12.251999999999953, 12.252000000000066},
				gapMin: 1.0439999999999827,
				gapMax: 4.314000000000078,
			},
		},
		regions: cisRegions{
			pages:    319,
			history:  315,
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
				{96.504, 122.508},
				{154.94, 199.064},
				{340.63, 406.738},
			}},
			appendices: [8]int{297, 299, 302, 305, 307, 308, 310, 313},
			main:       17,
			summary:    290,
		},
	}
}
