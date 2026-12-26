//go:build frameworksproof

package proof

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
)

const maxComparisonLine = 4 << 20

var comparisonFields = []string{"version", "kind", "before", "after", "previous_diff", "paired_abstention", "filter", "changes", "pass", "reason"}

type ComparisonSide struct {
	Release        string `json:"release"`
	RecipeSHA256   string `json:"recipe_sha256"`
	DumpSHA256     string `json:"dump_sha256"`
	CaseFileSHA256 string `json:"case_file_sha256"`
	ReportSHA256   string `json:"report_sha256"`
	QualityPass    bool   `json:"quality_pass"`
}

type ComparisonRow struct {
	Version      int                         `json:"version"`
	Kind         string                      `json:"kind"`
	Before       ComparisonSide              `json:"before"`
	After        ComparisonSide              `json:"after"`
	PreviousDiff build.ProofPreviousDiff     `json:"previous_diff"`
	Abstention   build.ProofPairedAbstention `json:"paired_abstention"`
	Filter       map[string]build.FilterGate `json:"filter"`
	Changes      build.ProofCaseChanges      `json:"changes"`
	Pass         bool                        `json:"pass"`
	Reason       string                      `json:"reason"`
}

func (r ComparisonRow) key() string {
	return r.Kind + "\x00" + r.Before.Release + "\x00" + r.After.Release
}

func EncodeComparisons(rows []ComparisonRow) ([]byte, error) {
	return EncodeLines(rows, ComparisonRow.key)
}

func DecodeComparisons(r io.Reader, f *Frozen, pins []ComparisonSide) ([]ComparisonRow, error) {
	pairs, err := comparisonPairs(f)
	if err != nil {
		return nil, err
	}
	sides, err := comparisonPins(f, pins)
	if err != nil {
		return nil, err
	}
	expected := map[string]bool{}
	for _, pair := range pairs {
		expected[ComparisonRow{Kind: pair.kind, Before: sides[pair.before], After: sides[pair.after]}.key()] = true
	}
	mismatch := fail(CodeEvidence, errors.New("comparison row mismatch"))
	var row ComparisonRow
	rows := []ComparisonRow{}
	err = DecodeLines(r, maxComparisonLine, comparisonFields, func(fields map[string]json.RawMessage) (string, error) {
		raw, keyErr := json.Marshal(fields)
		row = ComparisonRow{}
		if keyErr != nil || json.Unmarshal(raw, &row) != nil || !exactjson.MatchesJSON(raw, row) {
			return "", errors.New("invalid comparison row")
		}
		return row.key(), nil
	}, func(map[string]json.RawMessage) error {
		if row.Version != 1 || !expected[row.key()] || row.Before != sides[row.Before.Release] || row.After != sides[row.After.Release] {
			return mismatch
		}
		reason, reasonErr := comparisonReason(row)
		if reasonErr != nil {
			return reasonErr
		}
		if row.Reason != reason || row.Pass != (reason == "") {
			return mismatch
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(rows) != len(expected) {
		return nil, mismatch
	}
	return rows, nil
}

func comparisonPins(f *Frozen, pins []ComparisonSide) (map[string]ComparisonSide, error) {
	sides := map[string]ComparisonSide{}
	for _, pin := range pins {
		if err := checkComparisonSide(f, pin); err != nil {
			return nil, err
		}
		sides[pin.Release] = pin
	}
	if roster := 1 + 2*len(f.Pools); len(pins) != roster || len(sides) != roster {
		return nil, fail(CodeBinding, errors.New("comparison pins do not match the frozen releases"))
	}
	return sides, nil
}

func comparisonReason(row ComparisonRow) (string, error) {
	invalid := fail(CodeEvidence, errors.New("incomplete comparison evidence"))
	diff := row.PreviousDiff
	if hasNullList(reflect.ValueOf(row)) || diff.Status != "evaluated" || !hasExactly(diff.CaseSets, "public", "licensed") ||
		!hasExactly(row.Filter, "public", "licensed") || !hasExactly(row.Changes.Membership, "public", "licensed") || !closedAbstention(row) {
		return "", invalid
	}
	rank, filter := true, true
	for set, caller := range map[string]string{"public": "free-only", "licensed": "full"} {
		paired := diff.CaseSets[set]
		if paired.Caller != caller || !hasExactly(paired.Modes, "open", "filtered") {
			return "", invalid
		}
		for _, mode := range paired.Modes {
			if mode.Pass && (len(mode.Cases) == 0 || len(mode.LostHits) > 0) {
				return "", invalid
			}
			if !closedMetric(mode.PreviousRecall) || !closedMetric(mode.CurrentRecall) || !closedMetric(mode.PreviousMRR) || !closedMetric(mode.CurrentMRR) {
				return "", invalid
			}
			rank = rank && mode.Pass
		}
		gate := row.Filter[set]
		if gate.Pass != (len(gate.Losses) == 0) || gate.Gains < 0 {
			return "", invalid
		}
		filter = filter && gate.Pass
	}
	if diff.Pass != (rank && row.Abstention.Pass) || diff.Reason != row.Abstention.Reason {
		return "", invalid
	}
	switch {
	case len(row.Changes.Question) > 0:
		return CodePairedAbstention, nil
	case !rank:
		return CodePairedRank, nil
	case !row.Abstention.Pass:
		return CodePairedAbstention, nil
	case !filter:
		return CodeFilter, nil
	}
	return "", nil
}

func closedMetric(metric build.Metric) bool {
	status := build.MetricUnavailable
	if metric.Value != nil {
		status = build.MetricAvailable
	}
	return metric.Status == status && metric.Noise == build.MetricNoise && metric.Numerator >= 0 && metric.Denominator >= 0
}

func closedAbstention(row ComparisonRow) bool {
	evidence := row.Abstention
	if evidence.Version != 1 || evidence.Pass != (evidence.Reason == "") {
		return false
	}
	if len(row.Changes.Question) > 0 {
		return len(evidence.Sets) == 0 && evidence.Reason == build.ChangedQuestionReason
	}
	if !hasExactly(evidence.Sets, "public", "licensed") {
		return false
	}
	reason := ""
	for _, name := range []string{"public", "licensed"} {
		set := evidence.Sets[name]
		if set.Pass != (set.Reason == "") || set.Positives < 0 || set.Negatives < 0 {
			return false
		}
		if set.Pass && (set.Positives == 0 || set.Negatives == 0 || set.Previous == nil || set.Current == nil) {
			return false
		}
		if !set.Pass && !slices.Contains(build.PairedSetReasons(), set.Reason) {
			return false
		}
		if !set.Pass && reason == "" {
			reason = build.PairedSetFailure(name, set.Reason)
		}
		for _, flip := range set.Flips {
			if !closedFlip(flip.Class, flip.Mode, flip.Direction) {
				return false
			}
		}
	}
	return evidence.Reason == reason
}

func closedFlip(class, mode, direction string) bool {
	return (class == "positive" && (mode == "open" || mode == "filtered") || class == "negative" && mode == "open") &&
		(direction == "answered_to_abstained" || direction == "abstained_to_answered")
}

func hasExactly[V any](values map[string]V, names ...string) bool {
	for _, name := range names {
		if _, ok := values[name]; !ok {
			return false
		}
	}
	return len(values) == len(names)
}

func hasNullList(value reflect.Value) bool {
	switch value.Kind() {
	case reflect.Struct:
		for i := range value.NumField() {
			if hasNullList(value.Field(i)) {
				return true
			}
		}
	case reflect.Slice:
		if value.IsNil() {
			return true
		}
		for i := range value.Len() {
			if hasNullList(value.Index(i)) {
				return true
			}
		}
	case reflect.Map:
		if value.IsNil() {
			return true
		}
		for _, key := range value.MapKeys() {
			if hasNullList(value.MapIndex(key)) {
				return true
			}
		}
	}
	return false
}
