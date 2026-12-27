//go:build frameworksproof

package proof

var errRunUnverified = codedSentinel{message: "recorded run needs request traces", code: CodeEvidence}

func (RecordedRun) Verdict() error { return errRunUnverified }

func recordedRun(evidence RunEvidence) RecordedRun {
	run := RecordedRun{
		Pairs: evidence.Pairs, Releases: evidence.Releases, Pools: evidence.Pools, Outcomes: evidence.Outcomes,
		Comparisons: evidence.Comparisons, Retention: evidence.Retention, Unverified: RunClaims{Vectors: evidence.Vectors},
	}
	for _, gate := range evidence.Gates {
		if gate.Gate == parityGate {
			run.Unverified.Parity = append(run.Unverified.Parity, ParityClaim{Pool: gate.Key, Equal: gate.Pass})
			continue
		}
		run.Gates = append(run.Gates, gate)
	}
	return run
}
