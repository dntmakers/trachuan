//go:build frameworksproof

package proof

import (
	"encoding/json"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

const (
	replaySigned = iota
	replayRecorded
	replayBase
	replayBaseTrial
	replayTwo
	replayTwoTrial
)

func releaseReplays(t *testing.T, f *Frozen) []ReleaseReplay {
	t.Helper()
	replays := []ReleaseReplay{}
	for _, rel := range []string{f.Baseline.Active.Rel, f.Baseline.Recorded["two"].Rel, f.Pools[0].Baseline.Rel, f.Pools[0].Trial.Rel, f.Pools[1].Baseline.Rel, f.Pools[1].Trial.Rel} {
		release := outcomeRelease(rel)
		scored := outcomeScores(t, release, answered)
		raw, err := json.Marshal(scored)
		require.NoError(t, err)
		release.Report.Release = rel
		require.NoError(t, json.Unmarshal(raw, &release.Report.Cases))
		replays = append(replays, ReleaseReplay{Release: release, Scored: scored})
	}
	return replays
}

func (r *ReleaseReplay) rescore(t *testing.T, engine retentionEngine) {
	t.Helper()
	r.Scored = outcomeScores(t, r.Release, engine)
}

func (r *ReleaseReplay) rereport(t *testing.T, engine retentionEngine) {
	t.Helper()
	r.Release.Report.Cases = outcomeScores(t, r.Release, engine)
}

func instead(question, mode string, response serve.Response, err error) retentionEngine {
	return func(caller, asked, askedMode string) (serve.Response, error) {
		if asked == question && askedMode == mode {
			return response, err
		}
		return answered(caller, asked, askedMode)
	}
}

func replayGates(f *Frozen, failed ...string) []GateResult {
	base, two := f.Pools[0], f.Pools[1]
	recorded := f.Baseline.Recorded["two"].Rel
	gates := []GateResult{}
	for _, key := range []string{activeRel, recorded, base.Baseline.Rel, base.Trial.Rel, two.Baseline.Rel, two.Trial.Rel, activeRel + ":" + base.Baseline.Rel, recorded + ":" + two.Baseline.Rel} {
		gate := GateResult{Gate: "replay", Key: key, Pass: !slices.Contains(failed, key)}
		if !gate.Pass {
			gate.Reason = CodeReplayMismatch
		}
		gates = append(gates, gate)
	}
	return gates
}

func TestReconcileReplays_GatesEveryReleaseAndRebuild(t *testing.T) {
	f := replayFrozen()
	signedPair, recordedPair := activeRel+":"+f.Pools[0].Baseline.Rel, twoRel+":"+f.Pools[1].Baseline.Rel
	miss, later := serve.Response{}, serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-a:1#A"}, {Handle: "fw:fw-b:1#A"}, {Handle: "fw:fw-a:1#B"}}}
	for _, tc := range []struct {
		name   string
		edit   func([]ReleaseReplay)
		failed []string
	}{
		{"equal", func([]ReleaseReplay) {}, nil},
		{"report without near hit lists", func(r []ReleaseReplay) {
			for i := range r[replaySigned].Release.Report.Cases {
				for _, modes := range r[replaySigned].Release.Report.Cases[i].Results {
					for mode, outcome := range modes {
						if len(outcome.NearHits) == 0 {
							outcome.NearHits = nil
							modes[mode] = outcome
						}
					}
				}
			}
		}, nil},
		{"rank", func(r []ReleaseReplay) {
			r[replayBaseTrial].rescore(t, instead("private-free-a", "open", serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-a:1#B"}, {Handle: "fw:fw-a:1#A"}}}, nil))
		}, []string{f.Pools[0].Trial.Rel}},
		{"near hits alone", func(r []ReleaseReplay) {
			r[replayTwoTrial].rescore(t, instead("private-free-a", "filtered", later, nil))
		}, []string{f.Pools[1].Trial.Rel}},
		{"abstention", func(r []ReleaseReplay) {
			r[replayBaseTrial].rescore(t, instead("private-negative-a", "open", miss, nil))
		}, []string{f.Pools[0].Trial.Rel}},
		{"error only in the replay", func(r []ReleaseReplay) {
			r[replayBaseTrial].rescore(t, instead("private-free-a", "open", miss, serve.ErrInvalidRequest))
		}, []string{f.Pools[0].Trial.Rel}},
		{"error only in the report", func(r []ReleaseReplay) {
			r[replayBaseTrial].rereport(t, instead("private-free-a", "open", miss, serve.ErrInvalidRequest))
		}, []string{f.Pools[0].Trial.Rel}},
		{"rebuilt base with its own report", func(r []ReleaseReplay) {
			changed := instead("private-free-b", "open", miss, nil)
			r[replayBase].rescore(t, changed)
			r[replayBase].rereport(t, changed)
		}, []string{signedPair}},
		{"rebuilt expansion", func(r []ReleaseReplay) {
			r[replayTwo].rescore(t, instead("private-licensed-a", "filtered", miss, nil))
		}, []string{f.Pools[1].Baseline.Rel, recordedPair}},
		{"unverified case", func(r []ReleaseReplay) {
			r[replayBase].rescore(t, instead("private-unverified-a", "open", miss, serve.ErrInvalidRequest))
			r[replaySigned].rescore(t, instead("private-unverified-a", "open", miss, serve.ErrInvalidRequest))
		}, nil},
		{"changed label", func(r []ReleaseReplay) {
			r[replaySigned].Release.Cases[1].Target = "fw:fw-a:1#A"
			r[replaySigned].rescore(t, answered)
			r[replaySigned].rereport(t, answered)
		}, nil},
		{"changed review reason", func(r []ReleaseReplay) {
			for i := range r[replaySigned].Release.Cases {
				r[replaySigned].Release.Cases[i].Reason = "reviewed"
			}
		}, nil},
		{"case only in the rebuild", func(r []ReleaseReplay) {
			r[replaySigned].Release.Cases = r[replaySigned].Release.Cases[1:]
			r[replaySigned].rescore(t, answered)
			r[replaySigned].rereport(t, answered)
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replays := releaseReplays(t, f)
			tc.edit(replays)
			gates, err := ReconcileReplays(f, replays)
			require.NoError(t, err)
			require.Equal(t, replayGates(f, tc.failed...), gates)
		})
	}
}

func TestReconcileReplays_ComparesEveryField(t *testing.T) {
	f := replayFrozen()
	trial := f.Pools[0].Trial.Rel
	outcome := func(edit func(*build.CaseOutcome)) func(*build.CaseResult) {
		return func(r *build.CaseResult) {
			changed := r.Results["full"]["filtered"]
			edit(&changed)
			r.Results["full"]["filtered"] = changed
		}
	}
	for name, edit := range map[string]func(*build.CaseResult){
		"rank":                 outcome(func(o *build.CaseOutcome) { o.Rank++ }),
		"miss":                 outcome(func(o *build.CaseOutcome) { o.Miss = !o.Miss }),
		"abstention":           outcome(func(o *build.CaseOutcome) { o.Abstention = "abstained" }),
		"error":                outcome(func(o *build.CaseOutcome) { o.Error = true }),
		"current version hits": outcome(func(o *build.CaseOutcome) { o.CurrentHits-- }),
		"framework hits":       outcome(func(o *build.CaseOutcome) { o.FrameworkHits++ }),
		"near hit":             outcome(func(o *build.CaseOutcome) { o.NearHits = nil }),
		"missing mode":         func(r *build.CaseResult) { delete(r.Results["full"], "filtered") },
		"missing caller":       func(r *build.CaseResult) { delete(r.Results, "full") },
		"case set": func(r *build.CaseResult) {
			changed := r.CaseSets["public"]["open"]
			changed.FrameworkHits++
			r.CaseSets["public"]["open"] = changed
		},
		"missing case set": func(r *build.CaseResult) { delete(r.CaseSets, "public") },
		"filter":           func(r *build.CaseResult) { r.Filter["public"] = "fail" },
	} {
		t.Run(name, func(t *testing.T) {
			replays := releaseReplays(t, f)
			edit(&replays[replayBaseTrial].Release.Report.Cases[0])
			gates, err := ReconcileReplays(f, replays)
			require.NoError(t, err)
			require.Equal(t, replayGates(f, trial), gates)
		})
	}
}

func TestReconcileReplays_RefusesIncompleteEvidence(t *testing.T) {
	f := replayFrozen()
	refused := instead("private-free-a", "open", serve.Response{}, serve.ErrInvalidRequest)
	for _, tc := range []struct {
		name, code string
		edit       func([]ReleaseReplay) []ReleaseReplay
	}{
		{"same error in the report", CodeEvidence, func(r []ReleaseReplay) []ReleaseReplay {
			r[replayBaseTrial].rescore(t, refused)
			r[replayBaseTrial].rereport(t, refused)
			return r
		}},
		{"changed question", CodeBinding, func(r []ReleaseReplay) []ReleaseReplay {
			r[replaySigned].Release.Cases[0].Question = "private-changed"
			r[replaySigned].rescore(t, answered)
			return r
		}},
		{"changed question of a rejected case", CodeBinding, func(r []ReleaseReplay) []ReleaseReplay {
			r[replayRecorded].Release.Cases[5].Question = "private-changed"
			return r
		}},
		{"changed question with an equal error", CodeBinding, func(r []ReleaseReplay) []ReleaseReplay {
			r[replayBaseTrial].rescore(t, refused)
			r[replayBaseTrial].rereport(t, refused)
			r[replaySigned].Release.Cases[1].Question = "private-changed"
			r[replaySigned].rescore(t, answered)
			return r
		}},
		{"no unchanged accepted case", CodeEvidence, func(r []ReleaseReplay) []ReleaseReplay {
			for i := range r[replaySigned].Release.Cases {
				r[replaySigned].Release.Cases[i].Adjudication = "unverified"
			}
			r[replaySigned].rescore(t, answered)
			r[replaySigned].rereport(t, answered)
			return r
		}},
		{"report without a case", CodeEvidence, func(r []ReleaseReplay) []ReleaseReplay {
			r[replayTwo].Release.Report.Cases = r[replayTwo].Release.Report.Cases[1:]
			return r
		}},
		{"report in another order", CodeEvidence, func(r []ReleaseReplay) []ReleaseReplay {
			cases := r[replayTwo].Release.Report.Cases
			cases[0], cases[1] = cases[1], cases[0]
			return r
		}},
		{"replay without a case", CodeEvidence, func(r []ReleaseReplay) []ReleaseReplay {
			r[replayTwo].Scored = r[replayTwo].Scored[1:]
			return r
		}},
		{"missing release", CodeInternal, func(r []ReleaseReplay) []ReleaseReplay { return r[1:] }},
		{"repeated release", CodeInternal, func(r []ReleaseReplay) []ReleaseReplay { return append(r[:5], r[4]) }},
		{"unknown release", CodeInternal, func(r []ReleaseReplay) []ReleaseReplay {
			r[5].Release.Binding.Rel = "20990120"
			return r
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gates, err := ReconcileReplays(f, tc.edit(releaseReplays(t, f)))
			require.Equal(t, tc.code, Code(err))
			require.Nil(t, gates)
		})
	}
}
