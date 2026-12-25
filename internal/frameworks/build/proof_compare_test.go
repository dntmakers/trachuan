//go:build frameworksproof

package build

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	compareOldRelease = "20990101"
	compareNewRelease = "20990102"
	questionReason    = "Shared case question changed."
)

func compareCases() []GoldenCase {
	cases := []GoldenCase{
		{ID: "free-a", Code: "fw-alpha", Version: "1", Target: "fw:fw-alpha:1#A", Access: "free", Adjudication: "accepted"},
		{ID: "free-b", Code: "fw-alpha", Version: "1", Target: "fw:fw-alpha:1#B", Access: "free", Adjudication: "accepted"},
		{ID: "licensed-a", Code: "fw-beta", Version: "1", Target: "fw:fw-beta:1#A", Access: "licensed", Adjudication: "accepted"},
		{ID: "negative-a", Code: "absent", Negative: true, Adjudication: "accepted"},
		{ID: "negative-b", Code: "absent", Negative: true, Adjudication: "accepted"},
		{ID: "unverified", Code: "fw-beta", Version: "1", Target: "fw:fw-beta:1#B", Access: "licensed", Adjudication: "unverified"},
		{ID: "outside", Code: "fw-gamma", Version: "1", Adjudication: "out_of_release"},
	}
	for i := range cases {
		cases[i].Question = "private-" + cases[i].ID
	}
	return cases
}

func compareGolden(t *testing.T, cases []GoldenCase) []byte {
	t.Helper()
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	require.NoError(t, w.Write([]string{"id", "question", "framework_code", "version_label", "citation_norm", "expect_abstain", "expect_fail", "notes", "adjudication", "reason"}))
	for _, c := range cases {
		require.NoError(t, w.Write([]string{c.ID, c.Question, c.Code, c.Version, "", strconv.FormatBool(c.Negative), "false", "", c.Adjudication, ""}))
	}
	w.Flush()
	require.NoError(t, w.Error())
	return out.Bytes()
}

type comparedFixture struct {
	report EvaluationReport
	golden []byte
	cases  []GoldenCase
}

func newComparedFixture(t *testing.T, rel string, cases []GoldenCase) *comparedFixture {
	t.Helper()
	report := passingQualityReport()
	report.Version, report.Release, report.Cases = 1, rel, []CaseResult{}
	report.RecipeHashes, report.DumpSHA256 = map[string]string{"build": digest([]byte("recipe " + rel))}, digest([]byte("dump "+rel))
	f := &comparedFixture{report: report, golden: compareGolden(t, cases), cases: cases}
	for _, c := range cases {
		row := CaseResult{ID: c.ID, Adjudication: c.Adjudication, Target: c.Target, Code: c.Code, Version: c.Version, Access: c.Access, Negative: c.Negative, CaseSets: map[string]map[string]CaseOutcome{}, Results: map[string]map[string]CaseOutcome{}}
		for _, set := range []string{"public", "licensed"} {
			if !caseSetMember(row, set) {
				continue
			}
			modes := map[string]CaseOutcome{"open": {Rank: 2, Abstention: "answered"}, "filtered": {Rank: 2, Abstention: "answered"}}
			if c.Negative {
				modes = map[string]CaseOutcome{"open": {Abstention: "abstained"}}
			}
			row.CaseSets[set], row.Results[callerFor(set)] = modes, modes
		}
		f.report.Cases = append(f.report.Cases, row)
	}
	return f.settle()
}

func (f *comparedFixture) settle() *comparedFixture {
	f.report.CaseFileSHA256, f.report.CaseCounts = digest(f.golden), CountGoldenCases(f.cases)
	for i, row := range f.report.Cases {
		f.report.Cases[i].Filter = map[string]string{"public": CaseFilter(row, "public"), "licensed": CaseFilter(row, "licensed")}
	}
	for _, set := range []string{"public", "licensed"} {
		f.report.CaseSets[set] = ComputeMetrics(f.report.Cases, set, nil)
	}
	f.report.QualityPass = qualityPass(f.report)
	return f
}

func (f *comparedFixture) set(id, set, mode string, outcome CaseOutcome) {
	for _, row := range f.report.Cases {
		if row.ID == id {
			row.CaseSets[set][mode] = outcome
		}
	}
	f.settle()
}

func (f *comparedFixture) failFloor() {
	f.report.Floors["public"] = FloorResult{}
	f.settle()
}

func (f *comparedFixture) release(t *testing.T) ProofComparedRelease {
	t.Helper()
	return ProofComparedRelease{Report: marshalFixture(t, f.report), Golden: f.golden, Cases: f.cases}
}

func rankModes(diff ProofPreviousDiff) map[string]bool {
	modes := map[string]bool{}
	for set, c := range diff.CaseSets {
		for mode, m := range c.Modes {
			modes[set+"."+mode] = m.Pass
		}
	}
	return modes
}

func requireProofCode(t *testing.T, want string, err error) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, want, ProofFailureCode(err))
	require.NotContains(t, err.Error(), "private-")
}

func TestCompareProofLocal_UsesFailedBaselineUnchanged(t *testing.T) {
	old, next := newComparedFixture(t, compareOldRelease, compareCases()), newComparedFixture(t, compareNewRelease, compareCases())
	old.failFloor()
	require.False(t, old.report.QualityPass)
	before, after := old.release(t), next.release(t)
	_, _, err := parsePreviousReport(before.Report, compareNewRelease)
	require.Error(t, err)
	original := marshalFixture(t, []ProofComparedRelease{before, after})
	got, err := CompareProofLocal(before, after)
	require.NoError(t, err)
	require.Equal(t, original, marshalFixture(t, []ProofComparedRelease{before, after}))
	require.Equal(t, ProofReportBinding{Release: compareOldRelease, RecipeSHA256: digest([]byte("recipe " + compareOldRelease)), DumpSHA256: digest([]byte("dump " + compareOldRelease)), CaseFileSHA256: digest(before.Golden), ReportSHA256: digest(before.Report)}, got.Before)
	require.Equal(t, ProofReportBinding{Release: compareNewRelease, RecipeSHA256: digest([]byte("recipe " + compareNewRelease)), DumpSHA256: digest([]byte("dump " + compareNewRelease)), CaseFileSHA256: digest(after.Golden), ReportSHA256: digest(after.Report), QualityPass: true}, got.After)
	require.True(t, got.Diff.Pass)
	require.Equal(t, "evaluated", got.Diff.Status)
	require.True(t, got.Abstention.Pass)
	require.Equal(t, 1, got.Abstention.Version)
	require.Equal(t, map[string]bool{"public.open": true, "public.filtered": true, "licensed.open": true, "licensed.filtered": true}, rankModes(got.Diff))
	require.Equal(t, map[string]FilterGate{"public": {Pass: true, Losses: []string{}}, "licensed": {Pass: true, Losses: []string{}}}, got.Filter)
	require.Equal(t, ProofCaseChanges{Membership: map[string][]string{"public": {}, "licensed": {}}, Label: []string{}, Target: []string{}, Question: []string{}}, got.Changes)
}

func TestCompareProofLocal_FailsGatesWithCompleteEvidence(t *testing.T) {
	good := map[string]bool{"public.open": true, "public.filtered": true, "licensed.open": true, "licensed.filtered": true}
	for _, tc := range []struct {
		name       string
		edit       func(before, after *comparedFixture)
		failed     []string
		abstention string
	}{
		{"errored baseline", func(before, _ *comparedFixture) {
			before.set("licensed-a", "licensed", "filtered", CaseOutcome{Error: true, Miss: true, Abstention: "error"})
		}, []string{"licensed.filtered"}, "licensed paired abstention: Missing or invalid paired outcome."},
		{"lost public hit despite gain", func(_, after *comparedFixture) {
			after.set("free-a", "public", "open", CaseOutcome{Miss: true, Abstention: "answered"})
			after.set("free-b", "public", "open", CaseOutcome{Rank: 1, Abstention: "answered"})
		}, []string{"public.open"}, ""},
		{"new false answer", func(_, after *comparedFixture) {
			after.set("negative-a", "public", "open", CaseOutcome{Abstention: "answered"})
		}, nil, "public paired abstention: Open balanced accuracy declined."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := newComparedFixture(t, compareOldRelease, compareCases()), newComparedFixture(t, compareNewRelease, compareCases())
			tc.edit(before, after)
			got, err := CompareProofLocal(before.release(t), after.release(t))
			require.NoError(t, err)
			for mode := range good {
				require.Equal(t, !slices.Contains(tc.failed, mode), rankModes(got.Diff)[mode], mode)
			}
			require.Equal(t, tc.abstention, got.Abstention.Reason)
			require.Equal(t, tc.abstention == "", got.Abstention.Pass)
			require.Len(t, got.Abstention.Sets, 2)
			require.False(t, got.Diff.Pass)
			require.Equal(t, tc.abstention, got.Diff.Reason)
		})
	}
}

func TestCompareProofLocal_ChangedQuestionFailsWithCompleteRow(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   int
		edit func(*GoldenCase)
	}{
		{"question", 0, func(*GoldenCase) {}},
		{"target too", 0, func(c *GoldenCase) { c.Target = "fw:fw-alpha:1#C" }},
		{"label too", 0, func(c *GoldenCase) { c.Adjudication = "rejected" }},
		{"unverified case", 5, func(*GoldenCase) {}},
		{"case outside the release", 6, func(*GoldenCase) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cases := compareCases()
			cases[tc.id].Question += " "
			tc.edit(&cases[tc.id])
			got, err := CompareProofLocal(newComparedFixture(t, compareOldRelease, compareCases()).release(t), newComparedFixture(t, compareNewRelease, cases).release(t))
			require.NoError(t, err)
			require.Equal(t, []string{cases[tc.id].ID}, got.Changes.Question)
			require.False(t, got.Abstention.Pass)
			require.Equal(t, questionReason, got.Abstention.Reason)
			require.Empty(t, got.Abstention.Sets)
			require.False(t, got.Diff.Pass)
			require.Len(t, rankModes(got.Diff), 4)
		})
	}
}

func TestCompareProofLocal_ChangesExplainEveryExclusion(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func([]GoldenCase) []GoldenCase
		want ProofCaseChanges
	}{
		{"removed", func(c []GoldenCase) []GoldenCase { return c[1:] }, ProofCaseChanges{Membership: map[string][]string{"public": {"free-a"}, "licensed": {"free-a"}}}},
		{"added", func(c []GoldenCase) []GoldenCase {
			return append([]GoldenCase{{ID: "added", Question: "private-added", Code: "fw-beta", Version: "1", Target: "fw:fw-beta:1#C", Access: "licensed", Adjudication: "accepted"}}, c...)
		}, ProofCaseChanges{Membership: map[string][]string{"licensed": {"added"}}}},
		{"rejected", func(c []GoldenCase) []GoldenCase { c[1].Adjudication = "rejected"; return c }, ProofCaseChanges{Membership: map[string][]string{"public": {"free-b"}, "licensed": {"free-b"}}, Label: []string{"free-b"}}},
		{"newly accepted", func(c []GoldenCase) []GoldenCase { c[5].Adjudication = "accepted"; return c }, ProofCaseChanges{Membership: map[string][]string{"licensed": {"unverified"}}, Label: []string{"unverified"}}},
		{"retargeted", func(c []GoldenCase) []GoldenCase { c[0].Target = "fw:fw-alpha:1#C"; return c }, ProofCaseChanges{Target: []string{"free-a"}}},
		{"access", func(c []GoldenCase) []GoldenCase { c[2].Access = "free"; return c }, ProofCaseChanges{Membership: map[string][]string{"public": {"licensed-a"}}}},
		{"sign", func(c []GoldenCase) []GoldenCase {
			c[1].Negative, c[1].Target, c[1].Access = true, "", ""
			return c
		}, ProofCaseChanges{Label: []string{"free-b"}, Target: []string{"free-b"}}},
		{"rejected negative", func(c []GoldenCase) []GoldenCase { c[3].Adjudication = "rejected"; return c }, ProofCaseChanges{Membership: map[string][]string{"public": {"negative-a"}, "licensed": {"negative-a"}}, Label: []string{"negative-a"}}},
		{"entered release", func(c []GoldenCase) []GoldenCase {
			c[6].Adjudication, c[6].Target, c[6].Access = "accepted", "fw:fw-gamma:1#A", "licensed"
			return c
		}, ProofCaseChanges{Membership: map[string][]string{"licensed": {"outside"}}, Label: []string{"outside"}, Target: []string{"outside"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, next := compareCases(), tc.edit(compareCases())
			got, err := CompareProofLocal(newComparedFixture(t, compareOldRelease, old).release(t), newComparedFixture(t, compareNewRelease, next).release(t))
			require.NoError(t, err)
			want := ProofCaseChanges{Membership: map[string][]string{"public": {}, "licensed": {}}, Label: []string{}, Target: []string{}, Question: []string{}}
			for set, ids := range tc.want.Membership {
				want.Membership[set] = ids
			}
			want.Label, want.Target = append(want.Label, tc.want.Label...), append(want.Target, tc.want.Target...)
			require.Equal(t, want, got.Changes)
			explained := slices.Concat(got.Changes.Label, got.Changes.Membership["public"], got.Changes.Membership["licensed"])
			listed := slices.Concat(explained, got.Changes.Target)
			acceptedNegative := func(c GoldenCase) bool { return c.Negative && c.Adjudication == "accepted" }
			negatives := []string{}
			for _, c := range next {
				if acceptedNegative(c) && slices.ContainsFunc(old, func(p GoldenCase) bool { return p.ID == c.ID && acceptedNegative(p) }) {
					negatives = append(negatives, c.ID)
				}
			}
			for _, set := range []string{"public", "licensed"} {
				require.Equal(t, len(negatives), got.Abstention.Sets[set].Negatives)
				positives := got.Diff.CaseSets[set].Modes["open"].Cases
				for _, c := range slices.Concat(old, next) {
					switch {
					case !caseSetMember(CaseResult{Adjudication: c.Adjudication, Access: c.Access, Negative: c.Negative}, set):
					case c.Negative && !slices.Contains(negatives, c.ID):
						require.Contains(t, explained, c.ID)
					case !c.Negative && !slices.Contains(positives, c.ID):
						require.Contains(t, listed, c.ID)
					}
				}
			}
			raw, err := json.Marshal(got)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "private-")
		})
	}
}

func TestCompareProofLocal_ReportsCandidateFilterLoss(t *testing.T) {
	loss := CaseOutcome{Miss: true, Abstention: "answered"}
	old, next := newComparedFixture(t, compareOldRelease, compareCases()), newComparedFixture(t, compareNewRelease, compareCases())
	old.set("free-a", "public", "filtered", loss)
	old.set("licensed-a", "licensed", "filtered", loss)
	next.set("licensed-a", "licensed", "filtered", loss)
	got, err := CompareProofLocal(old.release(t), next.release(t))
	require.NoError(t, err)
	require.True(t, got.Diff.Pass)
	require.Equal(t, map[string]FilterGate{"public": {Pass: true, Losses: []string{}}, "licensed": {Losses: []string{"licensed-a"}}}, got.Filter)
}

func TestCompareProofLocal_RefusesUnboundSides(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		fixture    func(*testing.T, *comparedFixture)
		release    func(*ProofComparedRelease)
	}{
		{"unbound CSV", "binding", nil, func(r *ProofComparedRelease) { r.Golden = append(slices.Clone(r.Golden), '\n') }},
		{"missing CSV", "binding", nil, func(r *ProofComparedRelease) { r.Golden = nil }},
		{"missing report", "evidence", nil, func(r *ProofComparedRelease) { r.Report = nil }},
		{"unknown report field", "evidence", nil, func(r *ProofComparedRelease) { r.Report = append([]byte(`{"extra":1,`), r.Report[1:]...) }},
		{"question differs from CSV", "evidence", nil, func(r *ProofComparedRelease) { r.Cases[0].Question += " " }},
		{"report version", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.Version = 2 }, nil},
		{"report release", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.Release = "" }, nil},
		{"arbitrary release", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.Release = "other" }, nil},
		{"missing recipe digest", "evidence", func(_ *testing.T, f *comparedFixture) { delete(f.report.RecipeHashes, "build") }, nil},
		{"recipe digest", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.RecipeHashes["build"] = strings.Repeat("A", 64) }, nil},
		{"dump digest", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.DumpSHA256 = "other" }, nil},
		{"unreadable CSV without cases", "evidence", func(_ *testing.T, f *comparedFixture) {
			f.golden, f.cases, f.report.Cases = []byte("id\n"), []GoldenCase{}, []CaseResult{}
			f.settle()
		}, nil},
		{"report verdict", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.QualityPass = !f.report.QualityPass }, nil},
		{"unreadable CSV", "evidence", func(_ *testing.T, f *comparedFixture) { f.golden = []byte("id\n"); f.settle() }, nil},
		{"case missing from CSV", "evidence", func(t *testing.T, f *comparedFixture) { f.golden = compareGolden(t, f.cases[1:]); f.settle() }, nil},
		{"extra CSV case", "evidence", func(t *testing.T, f *comparedFixture) {
			f.golden = compareGolden(t, append(compareCases(), GoldenCase{ID: "extra", Question: "private-extra"}))
			f.settle()
		}, nil},
		{"empty question", "evidence", func(t *testing.T, f *comparedFixture) {
			renamed := compareCases()
			renamed[0].ID = "renamed"
			f.golden = compareGolden(t, renamed)
			f.cases[0].Question = ""
			f.settle()
		}, nil},
		{"duplicate case", "evidence", func(_ *testing.T, f *comparedFixture) {
			f.cases[1], f.report.Cases[1] = f.cases[0], f.report.Cases[0]
			f.settle()
		}, nil},
		{"report case missing", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.Cases = f.report.Cases[1:]; f.settle() }, nil},
		{"report target", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.Cases[0].Target = "other" }, nil},
		{"incomplete outcome", "evidence", func(_ *testing.T, f *comparedFixture) {
			delete(f.report.Cases[0].CaseSets["public"], "open")
			f.settle()
		}, nil},
		{"counts", "evidence", func(_ *testing.T, f *comparedFixture) { f.report.CaseCounts[0].Accepted++ }, nil},
	} {
		for _, side := range []string{"before", "after"} {
			t.Run(fmt.Sprint(tc.name, " ", side), func(t *testing.T) {
				var sides [2]ProofComparedRelease
				for i, rel := range []string{compareOldRelease, compareNewRelease} {
					f := newComparedFixture(t, rel, compareCases())
					changed := (i == 1) == (side == "after")
					if changed && tc.fixture != nil {
						tc.fixture(t, f)
					}
					sides[i] = f.release(t)
					if changed && tc.release != nil {
						tc.release(&sides[i])
					}
				}
				got, err := CompareProofLocal(sides[0], sides[1])
				requireProofCode(t, tc.code, err)
				require.Equal(t, ProofComparison{}, got)
			})
		}
	}
	same := newComparedFixture(t, compareOldRelease, compareCases()).release(t)
	_, err := CompareProofLocal(same, same)
	requireProofCode(t, "binding", err)
}

func TestCompareProofSigned_InvalidSignedReportIsBinding(t *testing.T) {
	for name, edit := range map[string]func(map[string]any){
		"unknown field": func(report map[string]any) { report["extra"] = 1 },
		"contradicted verdict": func(report map[string]any) {
			report["floors"].(map[string]any)["public"].(map[string]any)["pass"] = false
		},
		"missing recipe digest": func(report map[string]any) { report["recipe_hashes"] = map[string]any{} },
		"dump digest":           func(report map[string]any) { report["dump_sha256"] = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newSignedFixture(t, compareCases())
			signed := f.signed.release(t)
			var report map[string]any
			require.NoError(t, json.Unmarshal(signed.Report, &report))
			edit(report)
			signed.Report = marshalFixture(t, report)
			f.after.report.Previous.ReportSHA256 = digest(signed.Report)
			got, err := CompareProofSigned(signed, f.after.release(t), f.sidecar)
			requireProofCode(t, "binding", err)
			require.Equal(t, ProofComparison{}, got)
		})
	}
}

type signedFixture struct {
	signed  *comparedFixture
	after   *comparedFixture
	sidecar []byte
}

func newSignedFixture(t *testing.T, next []GoldenCase) signedFixture {
	t.Helper()
	f := signedFixture{signed: newComparedFixture(t, compareOldRelease, compareCases()), after: newComparedFixture(t, compareNewRelease, next)}
	f.after.set("negative-a", "public", "open", CaseOutcome{Abstention: "answered"})
	reference, prev, err := parsePreviousReport(marshalFixture(t, f.signed.report), compareNewRelease)
	require.NoError(t, err)
	f.after.report.Previous = reference
	frozen := &snapshotParseInputs{outputs: map[string]string{}}
	if !bytes.Equal(f.signed.golden, f.after.golden) {
		frozen = &snapshotParseInputs{loaded: map[string]bool{previousGoldenInput: true}, outputs: map[string]string{previousGoldenInput: digest(f.signed.golden)}, files: map[string][]byte{previousGoldenInput: f.signed.golden}}
	}
	f.sidecar = marshalFixture(t, compareRelease(frozen, prev, &f.after.report, f.after.cases, true))
	f.after.settle()
	return f
}

func marshalFixture(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

func TestCompareProofSigned_RecomputesStoredResults(t *testing.T) {
	retargeted, question := compareCases(), compareCases()
	retargeted[1].Target = "fw:fw-alpha:1#C"
	question[1].Question += " "
	for name, next := range map[string][]GoldenCase{"equal CSVs": compareCases(), "changed CSV": retargeted[1:], "changed question": question} {
		t.Run(name, func(t *testing.T) {
			f := newSignedFixture(t, next)
			got, err := CompareProofSigned(f.signed.release(t), f.after.release(t), f.sidecar)
			require.NoError(t, err)
			require.Equal(t, f.after.report.PreviousDiff, got.Diff)
			require.JSONEq(t, string(f.sidecar), string(marshalFixture(t, got.Abstention)))
			require.False(t, got.Abstention.Pass)
			require.Equal(t, name == "changed question", got.Abstention.Reason == questionReason)
			require.True(t, got.Before.QualityPass)
			require.False(t, got.After.QualityPass)
			if name == "changed question" {
				require.Equal(t, []string{"free-b"}, got.Changes.Question)
			}
		})
	}
}

func TestCompareProofSigned_RefusesDifferentStoredResults(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		edit       func(*signedFixture)
	}{
		{"previous release", "binding", func(f *signedFixture) { f.after.report.Previous.Rel = "20990103" }},
		{"previous digest", "binding", func(f *signedFixture) { f.after.report.Previous.ReportSHA256 = digest(nil) }},
		{"previous missing", "binding", func(f *signedFixture) { f.after.report.Previous = nil }},
		{"signed report failed", "binding", func(f *signedFixture) {
			f.signed.failFloor()
			f.after.report.Previous.ReportSHA256 = digest(marshalFixture(t, f.signed.report))
		}},
		{"signed CSV", "binding", func(f *signedFixture) { f.signed.golden = f.signed.golden[1:] }},
		{"signed case", "evidence", func(f *signedFixture) { f.signed.cases[0].Target = "other" }},
		{"diff verdict", "evidence", func(f *signedFixture) { f.after.report.PreviousDiff.Pass = true; f.after.settle() }},
		{"diff change list", "evidence", func(f *signedFixture) { f.after.report.PreviousDiff.Changes.Added = []string{"free-a"} }},
		{"sidecar flip", "evidence", func(f *signedFixture) {
			f.sidecar = bytes.Replace(f.sidecar, []byte("abstained_to_answered"), []byte("answered_to_abstained"), 1)
		}},
		{"sidecar missing", "evidence", func(f *signedFixture) { f.sidecar = nil }},
		{"sidecar extra field", "evidence", func(f *signedFixture) { f.sidecar = append([]byte(`{"extra":1,`), f.sidecar[1:]...) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSignedFixture(t, compareCases())
			state := func() []byte {
				return marshalFixture(t, []any{f.signed.release(t), f.after.release(t), f.sidecar})
			}
			original := state()
			tc.edit(&f)
			require.NotEqual(t, original, state())
			got, err := CompareProofSigned(f.signed.release(t), f.after.release(t), f.sidecar)
			requireProofCode(t, tc.code, err)
			require.Equal(t, ProofComparison{}, got)
		})
	}
	f := newSignedFixture(t, compareCases())
	missing := f.signed.release(t)
	missing.Report = nil
	_, err := CompareProofSigned(missing, f.after.release(t), f.sidecar)
	requireProofCode(t, "binding", err)
	f.after.report.Previous = nil
	_, err = CompareProofSigned(missing, f.after.release(t), f.sidecar)
	requireProofCode(t, "binding", err)
}
