//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"slices"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
)

const (
	runPools       = "pools.jsonl"
	runVectors     = "vectors.jsonl"
	runOutcomes    = "outcomes.jsonl"
	runComparisons = "comparisons.jsonl"
	runRetention   = "retention.jsonl"

	maxPoolLine   = 64 << 20
	maxVectorLine = 16 << 10
)

var (
	runFiles     = []string{runComparisons, runOutcomes, runPools, runRetention, runVectors}
	poolFields   = []string{"version", "release", "bindings", "membership", "runtime_deltas", "snapshot"}
	vectorFields = []string{"release", "case_id", "recipe_hash", "token_count", "vector_sha256"}
)

func encodeRunFiles(evidence RunEvidence) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, file := range []struct {
		name   string
		encode func() ([]byte, error)
	}{
		{runPools, func() ([]byte, error) {
			return EncodeLines(evidence.Pools, func(r PoolRow) string { return r.Release })
		}},
		{runVectors, func() ([]byte, error) { return EncodeLines(evidence.Vectors, vectorLineKey) }},
		{runOutcomes, func() ([]byte, error) { return EncodeOutcomes(evidence.Outcomes) }},
		{runComparisons, func() ([]byte, error) { return EncodeComparisons(evidence.Comparisons) }},
		{runRetention, func() ([]byte, error) { return EncodeRetention(evidence.Retention) }},
	} {
		raw, err := file.encode()
		if err != nil {
			return nil, err
		}
		files[file.name] = raw
	}
	return files, nil
}

func vectorLineKey(row VectorRow) string { return row.Release + "\x00" + row.CaseID }

func decodeRunFiles(f *Frozen, pairs []BuiltPair, files map[string][]byte) (RunEvidence, []ReleaseReplay, error) {
	releases, err := ReplayReleases(f, pairs)
	if err != nil {
		return RunEvidence{}, nil, err
	}
	evidence := RunEvidence{Pairs: pairs, Releases: releases}
	runtime, err := builtRuntime(pairs)
	if err != nil {
		return RunEvidence{}, nil, err
	}
	if evidence.Pools, err = decodePoolRows(bytes.NewReader(files[runPools]), releases, runtime); err != nil {
		return RunEvidence{}, nil, err
	}
	if evidence.Vectors, err = decodeVectorRows(bytes.NewReader(files[runVectors]), releases); err != nil {
		return RunEvidence{}, nil, err
	}
	if evidence.Outcomes, err = DecodeOutcomes(bytes.NewReader(files[runOutcomes]), releases); err != nil {
		return RunEvidence{}, nil, err
	}
	replays := recordedReplays(releases, evidence.Outcomes)
	if evidence.Comparisons, err = decodeRunComparisons(f, pairs, files[runComparisons]); err != nil {
		return RunEvidence{}, nil, err
	}
	var inputs []RetentionInput
	for _, replay := range replays {
		if replay.Release.Role == RoleTrial {
			inputs = append(inputs, retentionInputOf(replay))
		}
	}
	if evidence.Retention, err = DecodeRetention(bytes.NewReader(files[runRetention]), inputs); err != nil {
		return RunEvidence{}, nil, err
	}
	return evidence, replays, nil
}

func decodePoolRows(r io.Reader, releases []ReplayRelease, runtime map[string]string) ([]PoolRow, error) {
	bound := make(map[string]ReplayRelease, len(releases))
	for _, release := range releases {
		bound[release.Binding.Rel] = release
	}
	rows := []PoolRow{}
	err := DecodeLines(r, maxPoolLine, poolFields, func(fields map[string]json.RawMessage) (string, error) {
		release, ok := decodeString(fields["release"])
		if !ok {
			return "", errPoolEvidence
		}
		return release, nil
	}, func(fields map[string]json.RawMessage) error {
		raw, err := json.Marshal(fields)
		if err != nil {
			return fail(CodeEvidence, err)
		}
		row, err := DecodePoolRow(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		release, ok := bound[row.Release]
		if !ok {
			return errPoolEvidence
		}
		want, err := NewPoolRow(release, runtime, row.Snapshot)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(row, want) {
			return errPoolEvidence
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func decodeVectorRows(r io.Reader, releases []ReplayRelease) ([]VectorRow, error) {
	questions := map[VectorCaseKey]string{}
	for _, release := range releases {
		for _, item := range release.Cases {
			if scoredCase(item) {
				questions[VectorCaseKey{Release: release.Binding.Rel, CaseID: item.ID}] = item.Question
			}
		}
	}
	rows, used := []VectorRow{}, map[VectorCaseKey]string{}
	err := DecodeLines(r, maxVectorLine, vectorFields, func(fields map[string]json.RawMessage) (string, error) {
		release, releaseOK := decodeString(fields["release"])
		id, idOK := decodeString(fields["case_id"])
		if !releaseOK || !idOK {
			return "", ErrVectorEvidence
		}
		return vectorLineKey(VectorRow{Release: release, CaseID: id}), nil
	}, func(fields map[string]json.RawMessage) error {
		raw, err := json.Marshal(fields)
		if err != nil {
			return fail(CodeEvidence, err)
		}
		row, err := DecodeVectorRow(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		key := VectorCaseKey{Release: row.Release, CaseID: row.CaseID}
		question, ok := questions[key]
		if !ok {
			return ErrVectorEvidence
		}
		rows, used[key] = append(rows, row), question
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, CheckVectorRows(rows, used)
}

func recordedReplays(releases []ReplayRelease, rows []OutcomeRow) []ReleaseReplay {
	callers := make(map[string]map[string]map[string]build.CaseOutcome, len(rows))
	for _, row := range rows {
		callers[row.key()] = row.Callers
	}
	replays := make([]ReleaseReplay, 0, len(releases))
	for _, release := range releases {
		replay := ReleaseReplay{Release: release}
		for _, item := range release.Cases {
			results := callers[OutcomeRow{Release: release.Binding.Rel, CaseID: item.ID}.key()]
			result, _ := evaluate.ProofCaseResult(item, results)
			replay.Scored = append(replay.Scored, result)
		}
		replays = append(replays, replay)
	}
	return replays
}

func decodeRunComparisons(f *Frozen, pairs []BuiltPair, raw []byte) ([]ComparisonRow, error) {
	expected, err := compareRun(f, pairs)
	if err != nil {
		return nil, err
	}
	var pins []ComparisonSide
	for _, row := range expected {
		for _, side := range []ComparisonSide{row.Before, row.After} {
			if !slices.Contains(pins, side) {
				pins = append(pins, side)
			}
		}
	}
	rows, err := DecodeComparisons(bytes.NewReader(raw), f, pins)
	if err != nil {
		return nil, err
	}
	encoded, err := EncodeComparisons(expected)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(encoded, raw) {
		return nil, codedSentinel{message: "stored comparisons differ from the sealed reports", code: CodeEvidence}
	}
	return rows, nil
}
