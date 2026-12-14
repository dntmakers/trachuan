package parse

type cisDatabaseBox struct {
	block, index int
	box          pciBox
}

type cisDatabasePosition struct {
	page, layout int
	boxes        []cisDatabaseBox
}

func cisDatabasePositions() []cisDatabasePosition {
	positions := []cisDatabasePosition{
		{41, 2, []cisDatabaseBox{{1, 0, pciBox{83.424, 84.563, 159.024, 93.752}}, {2, 0, pciBox{191.424, 84.563, 294.024, 93.752}}}},
		{41, 3, []cisDatabaseBox{{3, 0, pciBox{83.424, 98.123, 164.424, 107.312}}, {4, 0, pciBox{191.424, 98.123, 321.024, 107.312}}}},
		{41, 4, []cisDatabaseBox{{3, 1, pciBox{83.424, 111.563, 142.824, 120.752}}, {4, 1, pciBox{191.424, 111.563, 277.824, 120.752}}}},
		{41, 5, []cisDatabaseBox{{5, 0, pciBox{83.424, 125.123, 137.424, 134.312}}, {5, 1, pciBox{191.424, 125.123, 299.424, 134.312}}}},
		{41, 7, []cisDatabaseBox{{6, 0, pciBox{83.424, 152.123, 148.224, 161.312}}, {7, 0, pciBox{191.424, 152.123, 261.624, 161.312}}}},
		{41, 8, []cisDatabaseBox{{6, 1, pciBox{83.424, 165.563, 148.224, 174.752}}, {7, 1, pciBox{191.424, 165.563, 288.624, 174.752}}}},
		{41, 12, []cisDatabaseBox{{9, 0, pciBox{83.424, 206.123, 461.47, 215.312}}}},
		{45, 14, []cisDatabaseBox{{10, 6, pciBox{153.02, 208.115, 237.245, 218.15}}}},
		{45, 16, []cisDatabaseBox{{11, 0, pciBox{153.02, 226.64, 377.12, 240.02}}}},
		{190, 0, []cisDatabaseBox{{0, 0, pciBox{72.024, 54.5562, 516.3504, 72.31968}}}},
		{190, 1, []cisDatabaseBox{{0, 1, pciBox{72.024, 75.5762, 215.9832, 93.33968}}}},
		{190, 2, []cisDatabaseBox{{1, 0, pciBox{72.024, 106.28, 188.16, 119.66}}}},
		{190, 4, []cisDatabaseBox{{2, 0, pciBox{93.384, 129.68, 146.096, 144.332}}}},
		{190, 6, []cisDatabaseBox{{3, 0, pciBox{72.024, 156.56, 140.772, 169.94}}}},
		{190, 7, []cisDatabaseBox{{4, 0, pciBox{93.384, 180.32, 253.562, 193.7}}}},
		{190, 8, []cisDatabaseBox{{4, 1, pciBox{93.384, 198.08, 242.162, 211.46}}}},
		{190, 10, []cisDatabaseBox{{5, 0, pciBox{72.024, 230.0, 148.716, 243.38}}}},
		{190, 12, []cisDatabaseBox{{6, 0, pciBox{84.864, 258.83, 134.112, 272.21}}}},
		{190, 13, []cisDatabaseBox{{8, 0, pciBox{266.21, 265.79, 308.786, 279.17}}, {11, 0, pciBox{435.31, 265.79, 458.062, 279.17}}, {12, 0, pciBox{472.78, 265.79, 495.532, 279.17}}, {13, 0, pciBox{510.22, 265.79, 532.972, 279.17}}}},
		{190, 14, []cisDatabaseBox{{6, 1, pciBox{87.504, 272.63, 131.628, 286.01}}}},
		{190, 16, []cisDatabaseBox{{9, 0, pciBox{153.02, 297.71, 311.12, 311.09}}}},
		{190, 17, []cisDatabaseBox{{7, 0, pciBox{103.22, 308.15, 115.892, 321.53}}, {10, 0, pciBox{165.02, 311.345, 401.405, 321.38}}, {14, 0, pciBox{480.58, 308.15, 487.828, 321.53}}, {15, 0, pciBox{518.02, 308.15, 525.268, 321.53}}}},
		{190, 18, []cisDatabaseBox{{10, 1, pciBox{153.02, 321.785, 360.029, 331.82}}}},
		{190, 20, []cisDatabaseBox{{18, 0, pciBox{153.02, 340.43, 419.072, 353.81}}}},
		{190, 21, []cisDatabaseBox{{20, 0, pciBox{165.02, 354.065, 404.861, 364.1}}}},
		{190, 22, []cisDatabaseBox{{19, 0, pciBox{103.22, 356.03, 115.892, 369.41}}, {20, 1, pciBox{153.02, 364.505, 405.911, 374.54}}, {16, 0, pciBox{480.58, 356.03, 487.828, 369.41}}, {17, 0, pciBox{518.02, 356.03, 525.268, 369.41}}}},
		{190, 24, []cisDatabaseBox{{20, 2, pciBox{153.02, 374.945, 230.087, 384.98}}}},
		{195, 33, []cisDatabaseBox{{12, 1, pciBox{107.42, 550.69, 140.9, 564.07}}}},
		{199, 51, []cisDatabaseBox{{53, 0, pciBox{160.46, 667.48, 469.628, 680.86}}}},
		{199, 52, []cisDatabaseBox{{52, 0, pciBox{76.224, 674.44, 92.94, 687.82}}, {54, 0, pciBox{486.1, 672.952, 496.432, 688.42}}, {55, 0, pciBox{518.74, 672.952, 529.072, 688.42}}}},
		{199, 53, []cisDatabaseBox{{53, 1, pciBox{160.46, 681.276, 226.556, 694.656}}}},
		{199, 55, []cisDatabaseBox{{57, 0, pciBox{160.46, 710.196, 446.444, 723.576}}}},
		{199, 56, []cisDatabaseBox{{56, 0, pciBox{76.224, 717.036, 92.94, 730.416}}, {58, 0, pciBox{486.1, 715.548, 496.432, 731.016}}, {59, 0, pciBox{518.74, 715.548, 529.072, 731.016}}}},
		{199, 57, []cisDatabaseBox{{57, 1, pciBox{160.46, 723.996, 295.784, 737.376}}}},
		{200, 3, []cisDatabaseBox{{1, 0, pciBox{76.224, 109.64, 89.616, 123.02}}, {2, 0, pciBox{160.46, 109.64, 329.156, 123.02}}}},
		{215, 25, []cisDatabaseBox{{37, 0, pciBox{77.184, 443.53, 93.9, 456.91}}, {38, 0, pciBox{161.42, 443.53, 458.684, 456.91}}, {39, 0, pciBox{485.98, 442.042, 496.312, 457.51}}, {40, 0, pciBox{518.74, 442.042, 529.072, 457.51}}}},
	}
	for _, w := range cisDatabaseWitnesses() {
		positions = append(positions,
			cisDatabasePosition{w.page, w.layout - 4, []cisDatabaseBox{{w.block - 1, w.previousLine, w.previous}}},
			cisDatabasePosition{w.page, w.layout, []cisDatabaseBox{{w.block, 0, w.box}}},
			cisDatabasePosition{w.page, w.layout + 1, []cisDatabaseBox{{w.block + 1, 0, w.following}}})
	}
	return append(positions, cisDatabaseHistoryPositions()...)
}
