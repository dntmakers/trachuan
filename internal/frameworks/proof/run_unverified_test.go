//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

var failedParity = GateResult{Gate: "free_only_parity", Key: "two", Reason: CodeFreeOnlyParity}

func storeRun(t *testing.T, r *runFixture) *storedRun {
	t.Helper()
	assembled, err := AssembleRun(r.frozen, r.evidence(t))
	require.NoError(t, err)
	return &storedRun{runFixture: r, record: assembled.Record, files: assembled.Files}
}

func (s *storedRun) setParity(t *testing.T, gate GateResult) {
	t.Helper()
	gates := s.gates(t)
	i := slices.IndexFunc(gates, func(g GateResult) bool { return g.Gate == gate.Gate && g.Key == gate.Key })
	require.GreaterOrEqual(t, i, 0)
	require.NotEqual(t, gate, gates[i])
	gates[i] = gate
	s.field(t, "gates", gates)
}

func (s *storedRun) dropVectors(t *testing.T, id string, releases ...string) {
	t.Helper()
	dropped := 0
	s.lines("vectors.jsonl", func(lines [][]byte) [][]byte {
		return slices.DeleteFunc(lines, func(line []byte) bool {
			var row VectorRow
			require.NoError(t, json.Unmarshal(line, &row))
			if row.CaseID != id || !slices.Contains(releases, row.Release) {
				return false
			}
			dropped++
			return true
		})
	})
	require.Equal(t, len(releases), dropped)
}

func TestRunGates_RefuseAParityPassTheFilesContradict(t *testing.T) {
	for name, change := range map[string]func(*runFixture){
		"public calibration": func(r *runFixture) { r.pairs[1].Trial.Run.Public.Threshold = .1 },
		"calibration scores": func(r *runFixture) { r.pairs[1].Baseline.Run.Public.Scores[1].Negative = true },
		"free-only outcome": func(r *runFixture) {
			r.scores["20990114"] = func(caller, question, mode string) (serve.Response, error) {
				if caller == "" && question == "private-free-b" && mode == "filtered" {
					return serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-a:1#B"}}}, nil
				}
				return answered(caller, question, mode)
			}
		},
		"unverified free-only outcome": func(r *runFixture) {
			r.scores["20990113"] = func(caller, question, mode string) (serve.Response, error) {
				if caller == "" && question == "private-unverified-a" {
					return serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-a:1#B"}}}, nil
				}
				return answered(caller, question, mode)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			collected := newRunFixture(t)
			change(collected)
			evidence, err := collected.collector(t).collect(t.Context(), collected.frozen, collected.pairs)
			require.Equal(t, CodeEvidence, Code(err))
			require.Zero(t, evidence)

			r := newRunFixture(t)
			change(r)
			r.parity["two"] = failedParity
			s := storeRun(t, r)
			decoded, err := s.decode(t)
			require.NoError(t, err)
			require.Equal(t, []ParityClaim{{Pool: "base", Equal: true}, {Pool: "two"}}, decoded.Unverified.Parity)
			s.setParity(t, GateResult{Gate: "free_only_parity", Key: "two", Pass: true})
			decoded, err = s.decode(t)
			require.Equal(t, CodeEvidence, Code(err))
			require.Zero(t, decoded)
		})
	}
}

func TestCheckParity_NeedsAComparedRequest(t *testing.T) {
	r := newRunFixture(t)
	evidence := r.evidence(t)
	parity := []GateResult{{Gate: "free_only_parity", Key: "base", Pass: true}, {Gate: "free_only_parity", Key: "two", Pass: true}}
	replays := recordedReplays(evidence.Releases, evidence.Outcomes)
	require.NoError(t, checkParity(r.frozen, r.pairs, replays, parity))
	for i, replay := range replays {
		if replay.Release.Pool == "two" {
			replays[i].Scored = slices.DeleteFunc(slices.Clone(replay.Scored), func(c build.CaseResult) bool { return c.Adjudication != "rejected" })
			require.Len(t, replays[i].Scored, 1)
		}
	}
	require.Equal(t, CodeEvidence, Code(checkParity(r.frozen, r.pairs, replays, parity)))
	parity[1] = failedParity
	require.Equal(t, CodeEvidence, Code(checkParity(r.frozen, r.pairs, replays, parity)))
}

func TestDecodeRunRecord_NeverPassesWithoutTraces(t *testing.T) {
	require.Equal(t, CodeEvidence, Code(RecordedRun{}.Verdict()))
	s := newStoredRun(t)
	collected := s.evidence(t)
	require.Empty(t, failedGates(collected))
	decoded, err := s.decode(t)
	require.NoError(t, err)
	require.Equal(t, CodeEvidence, Code(decoded.Verdict()))
	require.Len(t, decoded.Gates, len(collected.Gates)-2)
	for _, gate := range decoded.Gates {
		require.NotEqual(t, "free_only_parity", gate.Gate)
	}
	require.Equal(t, []ParityClaim{{Pool: "base", Equal: true}, {Pool: "two", Equal: true}}, decoded.Unverified.Parity)
	require.Equal(t, collected.Vectors, decoded.Unverified.Vectors)

	s.setParity(t, failedParity)
	decoded, err = s.decode(t)
	require.NoError(t, err)
	require.Equal(t, []ParityClaim{{Pool: "base", Equal: true}, {Pool: "two"}}, decoded.Unverified.Parity)
	require.Equal(t, CodeEvidence, Code(decoded.Verdict()))
}

func TestDecodeRunRecord_RefusesAMissingVector(t *testing.T) {
	for name, tc := range map[string]struct {
		id       string
		releases []string
		code     string
	}{
		"one recipe of a pool":         {"unverified-a", []string{"20990114"}, CodeEvidence},
		"a rebuilt pool":               {"unverified-a", []string{"20990113", "20990114"}, CodeEvidence},
		"the signed release":           {"unverified-a", []string{"20990101"}, CodeEvidence},
		"every calibrated search":      {"free-b", everyRelease, CodeEvidence},
		"every abstained search":       {"licensed-a", everyRelease, CodeEvidence},
		"every other answer, unproven": {"unverified-a", everyRelease, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStoredRun(t)
			s.dropVectors(t, tc.id, tc.releases...)
			decoded, err := s.decode(t)
			require.Equal(t, tc.code, Code(err))
			require.Equal(t, CodeEvidence, Code(decoded.Verdict()))
		})
	}
	t.Run("the row that disagrees", func(t *testing.T) {
		s := newStoredRun(t)
		s.lines("vectors.jsonl", func(lines [][]byte) [][]byte {
			i := slices.IndexFunc(lines, func(line []byte) bool {
				return bytes.Contains(line, []byte("20990114")) && bytes.Contains(line, []byte("unverified-a"))
			})
			var row VectorRow
			require.NoError(t, json.Unmarshal(lines[i], &row))
			lines[i] = bytes.Replace(lines[i], []byte(row.VectorSHA256), []byte(hexDigest("other")), 1)
			return lines
		})
		_, err := s.decode(t)
		require.Equal(t, CodeVector, Code(err))
		s.dropVectors(t, "unverified-a", "20990114")
		_, err = s.decode(t)
		require.Equal(t, CodeEvidence, Code(err))
	})
	t.Run("every row", func(t *testing.T) {
		s := newStoredRun(t)
		s.replace("vectors.jsonl", nil)
		_, err := s.decode(t)
		require.Equal(t, CodeEvidence, Code(err))
	})
}

func TestVectorRoster_AllowsAnotherLookupWhereThePoolsDiffer(t *testing.T) {
	r := newRunFixture(t)
	snapshot := poolSnapshotOf("fw-a")
	snapshot.Controls[0].Hash = hexDigest("changed")
	r.pools["20990101"] = snapshot
	r.lookups["20990101"] = []string{"unverified-a"}
	evidence := r.evidence(t)
	require.Equal(t, []GateResult{{Gate: "pools", Key: "20990101:20990111", Reason: CodeControl}}, failedGates(evidence))
	require.Len(t, evidence.Vectors, 29)
}

var everyRelease = []string{"20990101", "20990102", "20990111", "20990112", "20990113", "20990114"}

func foundNegative(caller, question, mode string) (serve.Response, error) {
	if question == "private-negative-b" {
		return serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-a:1#A"}}}, nil
	}
	return answered(caller, question, mode)
}

func TestVectorRoster_NeedsAVectorInEveryRelease(t *testing.T) {
	r := newRunFixture(t)
	snapshot := poolSnapshotOf("fw-a")
	snapshot.Controls[0].Hash = hexDigest("changed")
	r.pools["20990101"] = snapshot
	r.scores["20990101"] = func(string, string, string) (serve.Response, error) {
		return serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-a:1#A"}}}, nil
	}
	r.lookups["20990101"] = []string{"licensed-a", "negative-a", "negative-b", "unverified-a"}
	evidence := r.evidence(t)
	require.Len(t, evidence.Vectors, 26)
	r.lookups["20990101"] = append(r.lookups["20990101"], "free-b")
	evidence, err := r.collector(t).collect(t.Context(), r.frozen, r.pairs)
	require.Equal(t, CodeEvidence, Code(err))
	require.Zero(t, evidence)
}

func TestVectorRoster_NeedsTheVectorOfAPin(t *testing.T) {
	r := newRunFixture(t)
	for _, release := range everyRelease {
		r.scores[release] = foundNegative
	}
	for _, pair := range r.pairs {
		pair.Trial.Run.Entitled.Scores[3] = build.CalibrationObservation{CaseID: "negative-b", Negative: true, Lookup: true}
	}
	require.Len(t, r.evidence(t).Vectors, 30)
	for _, release := range everyRelease {
		r.lookups[release] = []string{"negative-b"}
	}
	evidence, err := r.collector(t).collect(t.Context(), r.frozen, r.pairs)
	require.Equal(t, CodeEvidence, Code(err))
	require.Zero(t, evidence)
}

func TestVectorRoster_RefusesAVectorOfALookup(t *testing.T) {
	r := newRunFixture(t)
	for _, release := range everyRelease {
		r.scores[release], r.lookups[release] = foundNegative, []string{"negative-b"}
	}
	for _, pair := range r.pairs {
		pair.Baseline.Run.Public.Scores[3] = build.CalibrationObservation{CaseID: "negative-b", Negative: true, Lookup: true}
		pair.Trial.Run.Public.Scores[3] = pair.Baseline.Run.Public.Scores[3]
		pair.Trial.Run.Entitled.Scores[3] = pair.Baseline.Run.Public.Scores[3]
	}
	require.Len(t, r.evidence(t).Vectors, 24)
	r.calls, r.lookups = nil, map[string][]string{}
	evidence, err := r.collector(t).collect(t.Context(), r.frozen, r.pairs)
	require.Equal(t, CodeEvidence, Code(err))
	require.Zero(t, evidence)
}
