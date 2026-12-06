package fetch

import (
	"fmt"
	"math"

	"danny.vn/trachuan/apps/corpus/internal/docx"
)

func appendixOrdinalStart(body []componentBodyProvision) (int, error) {
	maximum := 0
	for _, provision := range body {
		if provision.ParentNodeID == nil && provision.Ordinal > maximum {
			maximum = provision.Ordinal
		}
	}
	if maximum >= math.MaxInt32 {
		return 0, fmt.Errorf("appendix root ordinal overflow")
	}
	return maximum + 1, nil
}

func appendixUnitsForProof(units []docx.Unit, rootOrdinal int) ([]verifiedAppendixUnit, error) {
	if len(units) == 0 || rootOrdinal < 1 || rootOrdinal > math.MaxInt32 || int64(len(units)-1) > math.MaxInt32 {
		return nil, fmt.Errorf("invalid appendix ordinals")
	}
	result := make([]verifiedAppendixUnit, 0, len(units))
	for i, unit := range units {
		ordinal := i
		if i == 0 {
			ordinal = rootOrdinal
		}
		var parent *string
		if unit.ParentID != "" {
			value := unit.ParentID
			parent = &value
		}
		result = append(result, verifiedAppendixUnit{Provision: componentBodyProvision{NodeID: unit.ID, ParentNodeID: parent, Kind: "other", Label: unit.Label, Heading: unit.Heading, Ordinal: ordinal, Path: unit.Anchor, Text: unit.Text}, Locator: unit.Locator, Cells: unit.Cells})
	}
	return result, nil
}
