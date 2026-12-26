//go:build frameworksproof

package proof

import (
	"danny.vn/trachuan/internal/frameworks/build"
)

func checkVectorRoster(f *Frozen, evidence RunEvidence, pools []GateResult) error {
	embedded := map[string]map[string]bool{}
	for _, row := range evidence.Vectors {
		if embedded[row.Release] == nil {
			embedded[row.Release] = map[string]bool{}
		}
		embedded[row.Release][row.CaseID] = true
	}
	cases := make(map[string][]build.GoldenCase, len(evidence.Releases))
	for _, release := range evidence.Releases {
		rel := release.Binding.Rel
		if len(embedded[rel]) == 0 {
			return ErrVectorEvidence
		}
		cases[rel] = release.Cases
	}
	for _, row := range evidence.Outcomes {
		if abstained(row) && !embedded[row.Release][row.CaseID] {
			return ErrVectorEvidence
		}
	}
	for _, pair := range evidence.Pairs {
		for _, built := range []BuiltRelease{pair.Baseline, pair.Trial} {
			if !calibratedVectors(built.Run, embedded[built.Run.Release]) {
				return ErrVectorEvidence
			}
		}
	}
	for _, edge := range samePoolEdges(f) {
		if gatePassed(pools, poolsGate, edge.key()) && !sameEmbeddedCases(cases[edge.old], cases[edge.next], embedded[edge.old], embedded[edge.next]) {
			return ErrVectorEvidence
		}
	}
	return nil
}

func abstained(row OutcomeRow) bool {
	for _, modes := range row.Callers {
		for _, outcome := range modes {
			if outcome.Abstention == "abstained" {
				return true
			}
		}
	}
	return false
}

func calibratedVectors(run build.ProofBuiltRun, embedded map[string]bool) bool {
	for _, score := range run.Public.Scores {
		if score.Lookup && score.Negative && embedded[score.CaseID] {
			return false
		}
	}
	records := []build.CalibrationRecord{run.Public}
	if run.Entitled != nil {
		records = append(records, *run.Entitled)
	}
	for _, record := range records {
		for _, score := range record.Scores {
			if !score.Lookup && !embedded[score.CaseID] {
				return false
			}
		}
	}
	return true
}

func samePoolEdges(f *Frozen) []poolEdge {
	edges := originalEdges(f)
	for _, pool := range f.Pools {
		edges = append(edges, poolEdge{pool.Baseline.Rel, pool.Trial.Rel})
	}
	return edges
}

func gatePassed(gates []GateResult, gate, key string) bool {
	for _, result := range gates {
		if result.Gate == gate && result.Key == key {
			return result.Pass
		}
	}
	return false
}

func sameEmbeddedCases(old, next []build.GoldenCase, before, after map[string]bool) bool {
	originals := make(map[string]build.GoldenCase, len(old))
	for _, item := range old {
		originals[item.ID] = item
	}
	for _, item := range next {
		original, shared := originals[item.ID]
		if shared && unchangedCase(original, item) && before[item.ID] != after[item.ID] {
			return false
		}
	}
	return true
}
