package build

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvidence_InvariantCoverage(t *testing.T) {
	caller := func(name string) InvariantCaller {
		c := InvariantCaller{Caller: name, Pass: true, Classes: map[string]InvariantClass{}, Calibration: "pass", Failures: []InvariantFailure{}}
		for _, class := range InvariantClasses() {
			c.Classes[class] = InvariantClass{Status: "evaluated", Pass: true, PositiveControl: true}
		}
		return c
	}
	licensed := []string{"b", "a", "a"}
	for _, four := range []bool{false, true} {
		r := InvariantResult{Pass: true, MixedCoverage: "evaluated", Callers: []InvariantCaller{caller("free-only"), caller("a"), caller("b")}}
		require.True(t, validInvariant(r, licensed, four))
		r.Callers[2].Caller = "a"
		require.False(t, validInvariant(r, licensed, four))
		r.Callers[2].Caller = "b"
		r.Callers[2].Failures = []InvariantFailure{{Class: "body_index"}}
		require.False(t, validInvariant(r, licensed, four))
		r.Callers = r.Callers[:2]
		require.False(t, validInvariant(r, licensed, four))
		r.Callers = r.Callers[:1]
		r.MixedCoverage = "not_applicable"
		require.True(t, validInvariant(r, []string{"a", "a"}, four))
		for _, class := range InvariantClasses() {
			r.Callers[0].Classes[class] = InvariantClass{Status: "not_applicable", Pass: true}
		}
		if !four {
			r.Callers[0].Calibration = "not_applicable"
		}
		require.True(t, validInvariant(r, nil, four))
		require.False(t, validInvariant(r, nil, !four))
	}
}

func TestEvidence_PreviousCSVWithEqualHash(t *testing.T) {
	raw := []byte("fixture")
	hash := digest(raw)
	f := &snapshotParseInputs{outputs: map[string]string{previousGoldenInput: hash}, files: map[string][]byte{previousGoldenInput: raw}, loaded: map[string]bool{previousGoldenInput: true}}
	prev := previousReport{Cases: pairedRows(), CaseFileSHA256: hash}
	r := EvaluationReport{Previous: &previousReference{}, CaseFileSHA256: hash, EvaluationResult: EvaluationResult{Cases: pairedRows()}}
	require.False(t, pairedAbstention(f, prev, r, nil).Pass)
	delete(f.outputs, previousGoldenInput)
	require.True(t, pairedAbstention(f, prev, r, nil).Pass)
}
