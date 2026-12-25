package parse

func cisAWSStorageSubheads() []cisFieldSubhead {
	return []cisFieldSubhead{{
		owner: 26, field: 4,
		page: 82, layout: 23, block: 10,
		before: 1, after: 0,
		box:      pciBox{72.024, 421.5238, 437.51328, 437.1784},
		words:    7,
		wordSHA:  "2740bbef8bd23ab73167b0c12d547b6b18ff9451e414a992bb4a6d01bb309d5c",
		previous: cisSubheadNeighbor{layout: 21, block: 9, index: 0, box: pciBox{72.024, 393.83, 106.644, 407.21}, kind: cisLabel},
		next:     cisSubheadNeighbor{layout: 24, block: 11, index: 0, box: pciBox{93.384, 447.73, 520.954, 461.11}, kind: cisProse},
	}}
}
