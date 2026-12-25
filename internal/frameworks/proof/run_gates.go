//go:build frameworksproof

package proof

import (
	"encoding/json"
)

const (
	comparisonsGate = "comparisons"
	retentionGate   = "retention"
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
	if !closedParity(f, parity) {
		return nil, errGateEvidence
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
