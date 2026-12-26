//go:build frameworksproof

package proof

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
)

const (
	maxOutcomeLine = 64 << 10
	outcomeLimit   = 8
)

var (
	outcomeFields      = []string{"version", "release", "case_id", "adjudication", "target", "framework_code", "framework_version", "access", "negative", "callers", "case_sets", "filter"}
	errOutcomeMismatch = codedSentinel{message: "scored outcome mismatch", code: CodeEvidence}
)

type OutcomeRow struct {
	Version          int                                     `json:"version"`
	Release          string                                  `json:"release"`
	CaseID           string                                  `json:"case_id"`
	Adjudication     string                                  `json:"adjudication"`
	Target           string                                  `json:"target"`
	FrameworkCode    string                                  `json:"framework_code"`
	FrameworkVersion string                                  `json:"framework_version"`
	Access           string                                  `json:"access"`
	Negative         bool                                    `json:"negative"`
	Callers          map[string]map[string]build.CaseOutcome `json:"callers"`
	CaseSets         map[string]map[string]build.CaseOutcome `json:"case_sets"`
	Filter           map[string]string                       `json:"filter"`
}

func (r OutcomeRow) key() string { return r.Release + "\x00" + r.CaseID }

func NewOutcomeRows(release ReplayRelease, scored []build.CaseResult) ([]OutcomeRow, error) {
	if err := checkScored(release.Cases, scored); err != nil {
		return nil, err
	}
	rows := []OutcomeRow{}
	for i, item := range release.Cases {
		if scoredCase(item) {
			rows = append(rows, outcomeRow(release.Binding.Rel, scored[i]))
		}
	}
	return rows, nil
}

func checkScored(cases []build.GoldenCase, scored []build.CaseResult) error {
	if len(scored) != len(cases) {
		return errOutcomeMismatch
	}
	for i, item := range cases {
		if want, ok := scoredResult(item, scored[i].Results); !ok || !reflect.DeepEqual(scored[i], want) {
			return errOutcomeMismatch
		}
	}
	return nil
}

func scoredResult(item build.GoldenCase, results map[string]map[string]build.CaseOutcome) (build.CaseResult, bool) {
	result, ok := evaluate.ProofCaseResult(item, results)
	for _, modes := range results {
		for _, outcome := range modes {
			ok = ok && closedOutcome(outcome, item.Negative)
		}
	}
	return result, ok
}

func closedOutcome(o build.CaseOutcome, negative bool) bool {
	if o.NearHits == nil || o.CurrentHits < 0 || o.CurrentHits > o.FrameworkHits || o.FrameworkHits > outcomeLimit || len(o.NearHits) > o.FrameworkHits {
		return false
	}
	if (negative || o.Error) && o.FrameworkHits > 0 {
		return false
	}
	previous := 0
	for _, hit := range o.NearHits {
		if hit.Handle == "" || !slices.Contains([]string{"other_version", "parent", "child"}, hit.Kind) || hit.Rank <= previous || hit.Rank == o.Rank || hit.Rank > outcomeLimit {
			return false
		}
		previous = hit.Rank
	}
	return true
}

func outcomeRow(release string, result build.CaseResult) OutcomeRow {
	return OutcomeRow{
		Version: 1, Release: release, CaseID: result.ID, Adjudication: result.Adjudication, Target: result.Target,
		FrameworkCode: result.Code, FrameworkVersion: result.Version, Access: result.Access, Negative: result.Negative,
		Callers: result.Results, CaseSets: result.CaseSets, Filter: result.Filter,
	}
}

func EncodeOutcomes(rows []OutcomeRow) ([]byte, error) {
	return EncodeLines(rows, OutcomeRow.key)
}

func DecodeOutcomes(r io.Reader, releases []ReplayRelease) ([]OutcomeRow, error) {
	expected, err := outcomeGrid(releases)
	if err != nil {
		return nil, err
	}
	var row OutcomeRow
	line, rows := 0, []OutcomeRow{}
	err = DecodeLines(r, maxOutcomeLine, outcomeFields, func(fields map[string]json.RawMessage) (string, error) {
		raw, keyErr := json.Marshal(fields)
		row = OutcomeRow{}
		if keyErr != nil || json.Unmarshal(raw, &row) != nil || !exactjson.MatchesJSON(raw, row) {
			return "", errors.New("invalid outcome row")
		}
		line++
		return fmt.Sprintf("%010d", line), nil
	}, func(map[string]json.RawMessage) error {
		if len(rows) == len(expected) {
			return errOutcomeMismatch
		}
		want := expected[len(rows)]
		result, ok := scoredResult(want.item, row.Callers)
		if !ok || !reflect.DeepEqual(row, outcomeRow(want.release, result)) {
			return errOutcomeMismatch
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(rows) != len(expected) {
		return nil, errOutcomeMismatch
	}
	return rows, nil
}

type outcomeKey struct {
	release string
	item    build.GoldenCase
}

func (k outcomeKey) key() string { return k.release + "\x00" + k.item.ID }

func outcomeGrid(releases []ReplayRelease) ([]outcomeKey, error) {
	seen := map[string]bool{}
	grid := []outcomeKey{}
	for _, release := range releases {
		seen[release.Binding.Rel] = true
		for _, item := range release.Cases {
			if scoredCase(item) {
				grid = append(grid, outcomeKey{release: release.Binding.Rel, item: item})
			}
		}
	}
	if len(releases) == 0 || len(seen) != len(releases) {
		return nil, fail(CodeInternal, errors.New("replayed releases are missing or repeated"))
	}
	slices.SortFunc(grid, func(a, b outcomeKey) int { return cmp.Compare(a.key(), b.key()) })
	return grid, nil
}
