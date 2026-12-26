package parse

func cisAIMLTitle(rows []cisChecklistRow, headings []cisBodyHeading) bool {
	for i, h := range headings {
		if h.ID != "2.6.1" {
			continue
		}
		at := h.hyphenWrap
		return i < len(rows) && h.Page == 168 && h.Profile && rows[i].ID == h.ID && rows[i].Page == 513 && at > 0 && at+1 < len(h.Title) && h.Title[at-1:at+1] == "- " && rows[i].Title == h.Title[:at]+h.Title[at+1:]
	}
	return false
}

const cisAzureAIML100SHA = "70ea86e397e1f6ea053cf04380cb34e9284811e43a03d9a642c472dac47eaf53"
const cisAIMLMarkers = "eff1bacd9b5cb7f8afb0e48112104d1be52675fc23d5f73e9d3af9b112b35518"
const cisAIMLWide = "d73e94169ee2047e83b335e8daddc60f0286273223e753c61f3c658cd2f5ad4f"

func cisAzureAIML100() cisProfile {
	return cisProfile{
		gridSHA: "5b3f8f87ba5ea1a94175e40e0cc5ade0bba593ff6733107fdc68e2febfe04fdd",
		geometry: cisGeometry{
			width:             612.0,
			height:            792.0,
			contentX:          cisBand{72.024, 540.184},
			contentY:          cisBand{54.06, 747.816},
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
			paragraphGap: 4.548000000000002,
		},
		summary: cisSummary{
			adjacentMinimum:      6.840000000000032,
			centerTolerance:      0.5190000000000055,
			containmentTolerance: 1.4879999999999995,
			headerTolerance:      0.0,
			pageLocal:            true,
			id:                   cisBand{76.224, 112.956},
			title:                cisBand{160.46, 470.576},
			yes:                  cisBand{480.58, 501.988},
			no:                   cisBand{515.86, 533.92},
			firstHeader:          cisBand{102.68, 146.78},
			header:               cisBand{56.1, 100.1},
			gaps: cisBandSet{count: 2, slots: [10]cisBand{
				{0.2999999999999545, 0.4500000000000455},
				{15.41599999999994, 16.620000000000005},
			}},
		},
		text: cisText{
			labelLines:  cisLabelLines{10.375999999999976, 9.899999999999977, "6a944427ac86d8dbfd145d24824b4f69eaa83e03b2c70861bc0cf950622dbf24"},
			proseHeight: cisBand{13.379999999999939, 13.38000000000011},
			codeHeight:  cisBand{9.188999999999965, 9.189000000000078},
			baseline:    2.6999999999999886,
			grid: cisSmallGrid{pitch: 5.4, origins: [3]cisGridOrigin{
				1: {83.424, cisResidual{-0.004000000000075943, 0.07600000000002183}, cisResidual{-0.004000000000047521, 0.08000000000004093}},
				2: {118.94, cisResidual{-5.684341886080802e-14, 0.07999999999998408}, cisResidual{-5.684341886080802e-14, 0.07999999999998408}},
			}},
			margin: 0,
			mapping: cisMapping{
				centerTolerance:      0.15000000000000568,
				containmentTolerance: 0,
				headerTolerance:      0.07500000000004547,
				pageLocal:            true,
				mark:                 '●',
				gaps: cisBandSet{count: 2, slots: [10]cisBand{
					{0.25499999999996703, 0.5600000000000023},
					{8.489999999999895, 8.639999999999986},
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
					{5, 7},
					{16, 88},
				}},
				splitTolerance:  4.252499999999941,
				adjacentMinimum: 5.1580000000000155,
				headerHeight:    cisBand{13.379999999999995, 13.38000000000011},
				headerGap:       0.4500000000000455,
				singleTolerance: 4.177500000000009,
			},
			aiml: true,
			azureBands: cisAzureBands{
				prose: cisBandSet{count: 2, slots: [10]cisBand{
					{10.034999999999968, 10.035000000000082},
					{13.355999999999995, 13.356000000000009},
				}},
				marker: cisBand{14.65199999999993, 14.652000000000044},
				large:  cisBand{12.251999999999953, 12.252000000000066},
				gapMin: -0.036000000000001364,
				gapMax: 4.548000000000002,
			},
		},
		regions: cisRegions{
			pages:    552,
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
			appendices:  [8]int{521, 523, 528, 534, 537, 539, 543, 548},
			main:        18,
			summary:     510,
		},
	}
}

func cisAIMLAppendix() cisSummary {
	return cisSummary{
		pageLocal: true,
		id:        cisBand{77.184, 113.916}, title: cisBand{161.42, 469.4},
		yes: cisBand{485.98, 496.312}, no: cisBand{518.62, 528.952},
		gaps:            cisBandSet{count: 2, slots: [10]cisBand{{0.41600000000005366, 0.45000000000001705}, {6.656000000000063, 7.740000000000009}}},
		centerTolerance: 0.5040000000001328, containmentTolerance: 1.4880000000000564,
	}
}
