package steprecipe

import "slices"

const (
	controlsOne = "controls/1"
	controlsTwo = "controls/2"
)

type Combination struct {
	Schema   int    `json:"schema"`
	Snapshot int    `json:"snapshot"`
	Parse    int    `json:"parse"`
	Record   string `json:"record"`
}

func Combinations() []Combination {
	return []Combination{
		{Schema: 2, Snapshot: 2, Parse: 5, Record: controlsOne},
		{Schema: 2, Snapshot: 3, Parse: 6, Record: controlsOne},
		{Schema: 2, Snapshot: 4, Parse: 7, Record: controlsOne},
		{Schema: 3, Snapshot: 4, Parse: 8, Record: controlsTwo},
	}
}

func (c Combination) Valid() bool { return slices.Contains(Combinations(), c) }

func combinationFor(parse int) Combination {
	for _, c := range Combinations() {
		if c.Parse == parse {
			return c
		}
	}
	return Combination{}
}

func ReleaseSchema(parse int) int { return combinationFor(parse).Schema }

func RecordSchema(parse int) string { return combinationFor(parse).Record }

func OCRGate(parse int) int { return OCRSelection(combinationFor(parse).Snapshot) }

func ValidPair(snapshot, parse int) bool {
	c := combinationFor(parse)
	return c.Snapshot != 0 && c.Snapshot == snapshot
}
