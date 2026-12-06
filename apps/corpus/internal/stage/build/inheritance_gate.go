package build

import (
	"encoding/hex"
	"encoding/json"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

type inheritanceRow struct {
	Name        string  `json:"name"`
	Numerator   int     `json:"numerator"`
	Denominator int     `json:"denominator"`
	Floor       float64 `json:"floor"`
	Status      string  `json:"status"`
}

func (r inheritanceRow) MarshalJSON() ([]byte, error) {
	type row inheritanceRow
	var value *float64
	if r.Denominator > 0 {
		v := float64(r.Numerator) / float64(r.Denominator)
		value = &v
	}
	return json.Marshal(struct {
		row
		Value *float64 `json:"value"`
	}{row: row(r), Value: value})
}

type inheritanceGate struct {
	Articles          int                   `json:"articles"`
	Status            string                `json:"status"`
	Reason            string                `json:"reason,omitempty"`
	Rows              [3]inheritanceRow     `json:"rows"`
	ReferenceSHA256   *string               `json:"reference_sha256,omitempty"`
	AllEntryRows      *[3]inheritanceRow    `json:"all_entry_rows,omitempty"`
	ExcludedFragments *[]taxonomy.ArticleID `json:"excluded_fragments,omitempty"`
}

func inheritanceGateRows() [3]inheritanceRow {
	return [3]inheritanceRow{{Name: "level_2", Floor: 0.95}, {Name: "level_3", Floor: 0.90}, {Name: "deepest", Floor: 0.85}}
}

func finishInheritanceRows(gate *inheritanceGate, unavailable bool) {
	gate.Status = "pass"
	for i := range gate.Rows {
		row := &gate.Rows[i]
		row.Status = "pass"
		if unavailable || row.Denominator == 0 {
			row.Status = "unavailable"
		} else if float64(row.Numerator)/float64(row.Denominator) < row.Floor {
			row.Status = "fail"
		}
		if row.Status == "unavailable" {
			gate.Status = "unavailable"
		} else if row.Status == "fail" && gate.Status == "pass" {
			gate.Status = "fail"
		}
	}
}

func finishInheritanceGate(gate *inheritanceGate) {
	finishInheritanceRows(gate, gate.Articles < 100)
	if gate.Articles < 100 {
		gate.Reason = "fewer_than_100_articles"
	} else if gate.Status == "unavailable" {
		gate.Reason = "no_predictions"
	} else if gate.Status == "fail" {
		gate.Reason = "floor_failed"
	}
}

func finishReferenceGate(gate *inheritanceGate, invalidEntries bool) {
	reason := ""
	switch {
	case gate.ReferenceSHA256 == nil || *gate.ReferenceSHA256 == "":
		reason = "no_reference"
	case gate.Articles < 100:
		reason = "fewer_than_100_articles"
	case invalidEntries:
		reason = "reference_invalid"
	}
	if gate.AllEntryRows != nil {
		all := inheritanceGate{Rows: *gate.AllEntryRows}
		finishInheritanceRows(&all, reason != "")
		*gate.AllEntryRows = all.Rows
	}
	finishInheritanceRows(gate, reason != "")
	if reason == "" && gate.Status == "unavailable" {
		reason = "no_predictions"
	} else if reason == "" && gate.Status == "fail" {
		reason = "floor_failed"
	}
	gate.Reason = reason
}

func validInheritanceGate(gate inheritanceGate) bool {
	if gate.Articles < 0 || !validInheritanceRows(gate.Rows) {
		return false
	}
	if gate.ReferenceSHA256 != nil {
		return validReferenceGate(gate)
	}
	if gate.AllEntryRows != nil || gate.ExcludedFragments != nil {
		return false
	}
	original := gate
	gate.Reason = ""
	finishInheritanceGate(&gate)
	return gate == original
}

func validInheritanceRows(rows [3]inheritanceRow) bool {
	expected := inheritanceGateRows()
	for i, row := range rows {
		if row.Name != expected[i].Name || row.Floor != expected[i].Floor || row.Numerator < 0 || row.Denominator < row.Numerator {
			return false
		}
	}
	return true
}

func validReferenceGate(gate inheritanceGate) bool {
	if gate.AllEntryRows == nil || gate.ExcludedFragments == nil || !validInheritanceRows(*gate.AllEntryRows) || !validExcludedFragments(*gate.ExcludedFragments, gate.Articles) {
		return false
	}
	all, fragments := *gate.AllEntryRows, *gate.ExcludedFragments
	if !validReferenceCohorts(gate.Rows, all, gate.Articles, len(fragments)) {
		return false
	}
	digest := *gate.ReferenceSHA256
	if digest == "" {
		if gate.Articles != 0 {
			return false
		}
	} else if _, err := hex.DecodeString(digest); err != nil || len(digest) != 64 || strings.ToLower(digest) != digest {
		return false
	}
	rows := all
	recomputed := gate
	recomputed.AllEntryRows, recomputed.Reason = &rows, ""
	finishReferenceGate(&recomputed, gate.Reason == "reference_invalid")
	return recomputed.Status == gate.Status && recomputed.Reason == gate.Reason && recomputed.Rows == gate.Rows && rows == all
}

func validReferenceCohorts(gated, all [3]inheritanceRow, articles, fragments int) bool {
	nonFragment := articles - fragments
	for i := range gated {
		removedNumerator := all[i].Numerator - gated[i].Numerator
		removedDenominator := all[i].Denominator - gated[i].Denominator
		if gated[i].Numerator < 0 || gated[i].Numerator > gated[i].Denominator || removedDenominator < 0 || removedNumerator < 0 || removedNumerator > removedDenominator {
			return false
		}
		if nonFragment == 0 && (gated[i].Numerator != 0 || gated[i].Denominator != 0) {
			return false
		}
		if fragments == 0 && gated[i] != all[i] {
			return false
		}
	}
	return gated[0].Denominator >= nonFragment && all[0].Denominator-gated[0].Denominator >= fragments
}

func validExcludedFragments(fragments []taxonomy.ArticleID, articles int) bool {
	if len(fragments) > articles {
		return false
	}
	seen := map[taxonomy.ArticleID]bool{}
	for _, fragment := range fragments {
		if fragment.Key == "" || fragment.Anchor == "" || seen[fragment] {
			return false
		}
		seen[fragment] = true
	}
	return true
}
