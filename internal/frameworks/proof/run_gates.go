//go:build frameworksproof

package proof

import (
	"encoding/json"
	"maps"
	"slices"

	"danny.vn/trachuan/internal/frameworks/build"
)

const (
	comparisonsGate = "comparisons"
	retentionGate   = "retention"
	freeOnlyCaller  = "free-only"
)

var errGateEvidence = codedSentinel{message: "run gates incomplete", code: CodeEvidence}

func runGates(f *Frozen, replays []ReleaseReplay, evidence RunEvidence, parity []GateResult) ([]GateResult, error) {
	gates, err := ComparePoolRows(f, evidence.Pools)
	if err != nil {
		return nil, err
	}
	replayed, err := ReconcileReplays(f, replays)
	if err != nil {
		return nil, err
	}
	gates = append(gates, replayed...)
	if err = checkVectorRoster(f, evidence, gates); err != nil {
		return nil, err
	}
	if err = checkParity(f, evidence.Pairs, replays, parity); err != nil {
		return nil, err
	}
	gates = append(gates, parity...)
	for _, row := range evidence.Comparisons {
		gates = append(gates, GateResult{Gate: comparisonsGate, Key: row.Before.Release + ":" + row.After.Release, Pass: row.Pass, Reason: row.Reason})
	}
	retained := retentionGates(evidence.Retention)
	for _, pool := range f.Pools {
		gate, ok := retained[pool.Trial.Rel]
		if !ok {
			return nil, errGateEvidence
		}
		gates = append(gates, gate)
	}
	return gates, nil
}

func retentionGates(rows []RetentionRow) map[string]GateResult {
	gates := map[string]GateResult{}
	for _, row := range rows {
		gate, ok := gates[row.Release]
		if !ok {
			gate = GateResult{Gate: retentionGate, Key: row.Release, Pass: true}
		}
		if !row.Pass {
			gate.Pass, gate.Reason = false, row.Reason
		}
		gates[row.Release] = gate
	}
	return gates
}

func checkParity(f *Frozen, pairs []BuiltPair, replays []ReleaseReplay, parity []GateResult) error {
	if !closedParity(f, parity) {
		return errGateEvidence
	}
	stored := make(map[string][]build.CaseResult, len(replays))
	for _, replay := range replays {
		stored[replay.Release.Binding.Rel] = replay.Scored
	}
	for i, pool := range f.Pools {
		two, four := stored[pool.Baseline.Rel], stored[pool.Trial.Rel]
		if !slices.ContainsFunc(four, comparedFreeOnly) {
			return errNoParityRequest
		}
		equal := samePublicCalibration(pairs[i].Baseline.Run.Public, pairs[i].Trial.Run.Public) && slices.EqualFunc(two, four, sameFreeOnly)
		if parity[i].Pass && !equal {
			return errGateEvidence
		}
	}
	return nil
}

func comparedFreeOnly(scored build.CaseResult) bool { return len(scored.Results[freeOnlyCaller]) > 0 }

func sameFreeOnly(two, four build.CaseResult) bool {
	return two.ID == four.ID && maps.EqualFunc(two.Results[freeOnlyCaller], four.Results[freeOnlyCaller], sameOutcome)
}

func closedParity(f *Frozen, gates []GateResult) bool {
	if len(gates) != len(f.Pools) {
		return false
	}
	for i, pool := range f.Pools {
		want := GateResult{Gate: parityGate, Key: pool.Name, Pass: gates[i].Pass}
		if !want.Pass {
			want.Reason = CodeFreeOnlyParity
		}
		if gates[i] != want {
			return false
		}
	}
	return true
}

func recordedParity(raw json.RawMessage) ([]GateResult, error) {
	var gates, parity []GateResult
	if json.Unmarshal(raw, &gates) != nil {
		return nil, errGateEvidence
	}
	for _, gate := range gates {
		if gate.Gate == parityGate {
			parity = append(parity, gate)
		}
	}
	return parity, nil
}
