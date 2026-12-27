package testfixture

const (
	BlockBody = "Audit:\nRun it.\n\n$ one \\\n  two \\\n\n$ three\n\nA  B\n1  2\n\nA  B\n3  4"
	BlockList = `[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":1},{"format":"literal","first":3,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":12}]`
)

func BadBlockLists() map[string]string {
	return map[string]string{
		"empty list for a body": `[]`,
		"gap":                   `[{"format":"label","first":0,"last":0},{"format":"literal","first":3,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":12}]`,
		"overlap":               `[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":3},{"format":"literal","first":3,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":12}]`,
		"out of order":          `[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":1},{"format":"literal","first":3,"last":6},{"format":"table","first":11,"last":12},{"format":"table","first":8,"last":9}]`,
		"blank first line":      `[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":1},{"format":"literal","first":2,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":12}]`,
		"blank last line":       `[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":2},{"format":"literal","first":3,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":12}]`,
		"two-line label":        `[{"format":"label","first":0,"last":1},{"format":"literal","first":3,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":12}]`,
		"line past the end":     `[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":1},{"format":"literal","first":3,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":13}]`,
		"unknown format":        `[{"format":"x","first":0,"last":0}]`,
		"extra field":           `[{"format":"text","first":0,"last":12,"kind":"x"}]`,
		"not a block":           `[null]`,
	}
}
