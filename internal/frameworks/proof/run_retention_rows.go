//go:build frameworksproof

package proof

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/evaluate"
)

const maxRetentionLine = 64 << 10

var retentionFields = []string{"version", "release", "case_id", "target", "mode", "caller", "free_rank", "free_error", "rank", "error", "pass", "reason"}

type RetentionRow struct {
	Version   int    `json:"version"`
	Release   string `json:"release"`
	CaseID    string `json:"case_id"`
	Target    string `json:"target"`
	Mode      string `json:"mode"`
	Caller    string `json:"caller"`
	FreeRank  int    `json:"free_rank"`
	FreeError bool   `json:"free_error"`
	Rank      int    `json:"rank"`
	Error     bool   `json:"error"`
	Pass      bool   `json:"pass"`
	Reason    string `json:"reason"`
}

func (r RetentionRow) key() string {
	return r.Release + "\x00" + r.CaseID + "\x00" + r.Mode + "\x00" + r.Caller
}

func retentionRow(release string, result evaluate.RetentionResult) RetentionRow {
	row := RetentionRow{
		Version: 1, Release: release, CaseID: result.CaseID, Target: result.Target, Mode: result.Mode, Caller: result.Caller,
		FreeRank: result.FreeRank, FreeError: result.FreeError, Rank: result.Rank, Error: result.Error, Pass: result.Pass,
	}
	if !row.Pass {
		row.Reason = CodeRetention
	}
	return row
}

func EncodeRetention(rows []RetentionRow) ([]byte, error) {
	return EncodeLines(rows, RetentionRow.key)
}

func DecodeRetention(r io.Reader, want []RetentionInput) ([]RetentionRow, error) {
	expected, err := retentionGrid(want)
	if err != nil {
		return nil, err
	}
	mismatch := fail(CodeEvidence, errors.New("retention row mismatch"))
	var row RetentionRow
	line, rows := 0, []RetentionRow{}
	err = DecodeLines(r, maxRetentionLine, retentionFields, func(fields map[string]json.RawMessage) (string, error) {
		raw, keyErr := json.Marshal(fields)
		row = RetentionRow{}
		if keyErr != nil || json.Unmarshal(raw, &row) != nil || !exactjson.MatchesJSON(raw, row) {
			return "", errors.New("invalid retention row")
		}
		line++
		return fmt.Sprintf("%010d", line), nil
	}, func(map[string]json.RawMessage) error {
		if len(rows) == len(expected) || !matchesRetention(row, expected[len(rows)]) {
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

func retentionGrid(want []RetentionInput) ([]RetentionRow, error) {
	releases := map[string]bool{}
	var grid []RetentionRow
	for _, in := range want {
		rows, err := in.expectedRows()
		if err != nil {
			return nil, err
		}
		releases[in.Release] = true
		grid = append(grid, rows...)
	}
	if len(want) == 0 || len(releases) != len(want) {
		return nil, fail(CodeBinding, errors.New("retention releases are missing or repeated"))
	}
	slices.SortFunc(grid, func(a, b RetentionRow) int { return cmp.Compare(a.key(), b.key()) })
	return grid, nil
}

func matchesRetention(row, expected RetentionRow) bool {
	if expected.Caller == evaluate.RetentionFullCaller {
		return row == expected
	}
	result, valid := evaluate.RetentionResult{
		CaseID: expected.CaseID, Target: expected.Target, Mode: expected.Mode, Caller: expected.Caller, FreeRank: expected.FreeRank, FreeError: expected.FreeError,
	}.Settle(row.Rank, row.Error)
	return valid && row == retentionRow(expected.Release, result)
}
