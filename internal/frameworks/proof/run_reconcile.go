//go:build frameworksproof

package proof

import (
	"errors"
	"maps"
	"slices"

	"danny.vn/trachuan/internal/frameworks/build"
)

const replayGate = "replay"

var errReplayEvidence = codedSentinel{message: "replay evidence incomplete", code: CodeEvidence}

func ReconcileReplays(f *Frozen, replays []ReleaseReplay) ([]GateResult, error) {
	if f == nil {
		return nil, errNoFreeze
	}
	stored, err := replaysByRelease(f, replays)
	if err != nil {
		return nil, err
	}
	edges := originalEdges(f)
	for _, edge := range edges {
		if err = checkSharedQuestions(stored[edge.old].Release.Cases, stored[edge.next].Release.Cases); err != nil {
			return nil, err
		}
	}
	gates := make([]GateResult, 0, len(replays)+len(edges))
	for _, replay := range replays {
		equal, compareErr := reproducesReport(replay)
		if compareErr != nil {
			return nil, compareErr
		}
		gates = append(gates, replayResult(replay.Release.Binding.Rel, equal))
	}
	for _, edge := range edges {
		equal, compareErr := reproducesOriginal(stored[edge.old], stored[edge.next])
		if compareErr != nil {
			return nil, compareErr
		}
		gates = append(gates, replayResult(edge.key(), equal))
	}
	return gates, nil
}

func replayResult(key string, equal bool) GateResult {
	if equal {
		return GateResult{Gate: replayGate, Key: key, Pass: true}
	}
	return GateResult{Gate: replayGate, Key: key, Reason: CodeReplayMismatch}
}

func replaysByRelease(f *Frozen, replays []ReleaseReplay) (map[string]ReleaseReplay, error) {
	wanted := map[string]bool{f.Baseline.Active.Rel: true}
	for _, run := range f.Baseline.Recorded {
		wanted[run.Rel] = true
	}
	for _, pool := range f.Pools {
		wanted[pool.Baseline.Rel], wanted[pool.Trial.Rel] = true, true
	}
	stored := make(map[string]ReleaseReplay, len(replays))
	for _, replay := range replays {
		rel := replay.Release.Binding.Rel
		if _, repeated := stored[rel]; repeated || !wanted[rel] {
			return nil, fail(CodeInternal, errors.New("replays do not match the frozen releases"))
		}
		if err := checkScored(replay.Release.Cases, replay.Scored); err != nil {
			return nil, err
		}
		stored[rel] = replay
	}
	if len(stored) != len(wanted) {
		return nil, fail(CodeInternal, errors.New("replays do not match the frozen releases"))
	}
	return stored, nil
}

func checkSharedQuestions(old, next []build.GoldenCase) error {
	questions := make(map[string]string, len(old))
	for _, item := range old {
		questions[item.ID] = item.Question
	}
	for _, item := range next {
		if question, shared := questions[item.ID]; shared && question != item.Question {
			return fail(CodeBinding, errors.New("a shared case has another question"))
		}
	}
	return nil
}

func reproducesReport(replay ReleaseReplay) (bool, error) {
	reported := replay.Release.Report.Cases
	if len(reported) != len(replay.Scored) {
		return false, errReplayEvidence
	}
	equal := true
	for i, scored := range replay.Scored {
		if reported[i].ID != scored.ID {
			return false, errReplayEvidence
		}
		if scored.Adjudication != "accepted" {
			continue
		}
		same, err := sameResult(reported[i], scored)
		if err != nil {
			return false, err
		}
		equal = equal && same
	}
	return equal, nil
}

func reproducesOriginal(old, next ReleaseReplay) (bool, error) {
	originals := make(map[string]int, len(old.Scored))
	for i, item := range old.Release.Cases {
		originals[item.ID] = i
	}
	equal, unchanged := true, 0
	for i, item := range next.Release.Cases {
		at, shared := originals[item.ID]
		if !shared || item.Adjudication != "accepted" || !unchangedCase(old.Release.Cases[at], item) {
			continue
		}
		unchanged++
		same, err := sameResult(old.Scored[at], next.Scored[i])
		if err != nil {
			return false, err
		}
		equal = equal && same
	}
	if unchanged == 0 {
		return false, errReplayEvidence
	}
	return equal, nil
}

func unchangedCase(old, next build.GoldenCase) bool {
	old.Reason, next.Reason = "", ""
	return old == next
}

func sameResult(want, got build.CaseResult) (bool, error) {
	for caller, modes := range got.Results {
		for mode, outcome := range modes {
			if outcome.Error && want.Results[caller][mode].Error {
				return false, errReplayEvidence
			}
		}
	}
	return sameOutcomes(want.Results, got.Results) && sameOutcomes(want.CaseSets, got.CaseSets) && maps.Equal(want.Filter, got.Filter), nil
}

func sameOutcomes(want, got map[string]map[string]build.CaseOutcome) bool {
	return maps.EqualFunc(want, got, func(a, b map[string]build.CaseOutcome) bool {
		return maps.EqualFunc(a, b, sameOutcome)
	})
}

func sameOutcome(a, b build.CaseOutcome) bool {
	return a.Rank == b.Rank && a.Miss == b.Miss && a.Abstention == b.Abstention && a.Error == b.Error &&
		a.CurrentHits == b.CurrentHits && a.FrameworkHits == b.FrameworkHits && slices.Equal(a.NearHits, b.NearHits)
}
