//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

const (
	matrixSigned = "20990101"
	matrixFailed = "failed"
)

var (
	matrixMiss    = build.CaseOutcome{Miss: true, Abstention: "answered"}
	matrixAnswer  = build.CaseOutcome{Abstention: "answered"}
	matrixCallers = map[string]string{"public": "free-only", "licensed": "full"}
)

type matrixFixture struct {
	names    []string
	cases    map[string][]build.GoldenCase
	outcomes map[string]build.CaseOutcome
	scored   func(rel string, cases []build.GoldenCase) []build.CaseResult
	mixed    []string
}

type matrixInputs struct {
	frozen *Frozen
	signed build.ProofComparedRelease
	pools  []ComparisonPool
	pins   []ComparisonSide
}

func newMatrix(names ...string) *matrixFixture {
	if len(names) == 0 {
		names = []string{"base", "two", "eight"}
	}
	m := &matrixFixture{names: names, cases: map[string][]build.GoldenCase{}, outcomes: map[string]build.CaseOutcome{}}
	for _, name := range append([]string{"signed"}, names...) {
		m.cases[name] = matrixCases()
	}
	return m
}

func matrixCases() []build.GoldenCase {
	cases := []build.GoldenCase{
		{ID: "free-a", Code: "fw-a", Version: "1", Target: "fw:fw-a:1#A", Access: "free", Adjudication: "accepted"},
		{ID: "free-b", Code: "fw-a", Version: "1", Target: "fw:fw-a:1#B", Access: "free", Adjudication: "accepted"},
		{ID: "licensed-a", Code: "fw-b", Version: "1", Target: "fw:fw-b:1#A", Access: "licensed", Adjudication: "accepted"},
		{ID: "negative-a", Code: "absent", Negative: true, Adjudication: "accepted"},
		{ID: "negative-b", Code: "absent", Negative: true, Adjudication: "accepted"},
	}
	for i := range cases {
		cases[i].Question = "private-" + cases[i].ID
	}
	return cases
}

func (m *matrixFixture) rel(name, mode string) string {
	for i, pool := range m.names {
		if pool == name {
			offset := 11 + 2*i
			if mode == "trial" {
				offset++
			}
			return fmt.Sprint(20990100 + offset)
		}
	}
	return matrixSigned
}

func (m *matrixFixture) set(rel, id, set, mode string, outcome build.CaseOutcome) {
	m.outcomes[rel+" "+id+" "+set+" "+mode] = outcome
}

func matrixGolden(t *testing.T, cases []build.GoldenCase) []byte {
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

func matrixJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

func (m *matrixFixture) report(t *testing.T, rel, name string) build.EvaluationReport {
	t.Helper()
	threshold := .5
	report := build.EvaluationReport{
		Version: 1, Release: rel, DumpSHA256: sum([]byte("dump " + rel)), RecipeHashes: map[string]string{"build": sum([]byte("recipe " + rel))},
		CaseFileSHA256: sum(matrixGolden(t, m.cases[name])), CaseCounts: build.CountGoldenCases(m.cases[name]), CalibrationSHA256: sum([]byte("calibration")), Threshold: &threshold,
		EvaluationResult: build.EvaluationResult{Restored: true, RetrievalRecipeStatus: "measured", Invariant: build.InvariantResult{Pass: true}, CaseSets: map[string]build.CaseSetMetrics{}},
		RestoredEdges:    build.RestoredEdgesResult{Pass: true}, Downstream: build.DownstreamCheckResult{Pass: true},
		Floors: map[string]build.FloorResult{"public": {Pass: true}, "licensed": {Pass: true}},
	}
	report.PreviousDiff.Status, report.PreviousDiff.Pass = "not_applicable", true
	report.QualityPass = true
	if _, failed := m.outcomes[rel+" "+matrixFailed]; failed {
		report.Floors["public"] = build.FloorResult{}
		report.QualityPass = false
	}
	for _, c := range m.cases[name] {
		row := build.CaseResult{ID: c.ID, Adjudication: c.Adjudication, Target: c.Target, Code: c.Code, Version: c.Version, Access: c.Access, Negative: c.Negative, CaseSets: map[string]map[string]build.CaseOutcome{}, Results: map[string]map[string]build.CaseOutcome{}}
		for set, caller := range matrixCallers {
			if c.Adjudication != "accepted" || !c.Negative && set == "public" && c.Access != "free" {
				continue
			}
			modes := map[string]build.CaseOutcome{"open": {Abstention: "abstained"}}
			if !c.Negative {
				modes = map[string]build.CaseOutcome{"open": {Rank: 2, Abstention: "answered"}, "filtered": {Rank: 2, Abstention: "answered"}}
			}
			for mode := range modes {
				if outcome, ok := m.outcomes[rel+" "+c.ID+" "+set+" "+mode]; ok {
					modes[mode] = outcome
				}
			}
			row.CaseSets[set], row.Results[caller] = modes, modes
		}
		row.Filter = map[string]string{"public": build.CaseFilter(row, "public"), "licensed": build.CaseFilter(row, "licensed")}
		report.Cases = append(report.Cases, row)
	}
	if m.scored != nil {
		names, coverage := build.InvariantCallers(m.mixed)
		report.Invariant.MixedCoverage = coverage
		for _, name := range names {
			report.Invariant.Callers = append(report.Invariant.Callers, build.InvariantCaller{Caller: name})
		}
		report.Cases = m.scored(rel, m.cases[name])
	}
	for set := range matrixCallers {
		report.CaseSets[set] = build.ComputeMetrics(report.Cases, set, nil)
		report.QualityPass = report.QualityPass && report.CaseSets[set].Filter.Pass
	}
	return report
}

func (m *matrixFixture) release(t *testing.T, rel, name string) (build.EvaluationReport, build.ProofComparedRelease) {
	t.Helper()
	report := m.report(t, rel, name)
	return report, build.ProofComparedRelease{Report: matrixJSON(t, report), Golden: matrixGolden(t, m.cases[name]), Cases: m.cases[name]}
}

func succeed(t *testing.T, signed build.ProofComparedRelease, report *build.EvaluationReport, release *build.ProofComparedRelease) []byte {
	t.Helper()
	compared, err := build.CompareProofLocal(signed, *release)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(fmt.Appendf(nil, `{"previous":{"rel":"%s","report_sha256":"%s"}}`, matrixSigned, sum(signed.Report)), report))
	report.PreviousDiff = compared.Diff
	report.QualityPass = report.QualityPass && compared.Diff.Pass
	release.Report = matrixJSON(t, report)
	return matrixJSON(t, compared.Abstention)
}

func matrixPin(report build.EvaluationReport, raw []byte) ComparisonSide {
	return ComparisonSide{Release: report.Release, RecipeSHA256: report.RecipeHashes["build"], DumpSHA256: report.DumpSHA256, CaseFileSHA256: report.CaseFileSHA256, ReportSHA256: sum(raw), QualityPass: report.QualityPass}
}

func (m *matrixFixture) inputs(t *testing.T) matrixInputs {
	t.Helper()
	signedReport, signed := m.release(t, matrixSigned, "signed")
	in := matrixInputs{signed: signed, pins: []ComparisonSide{matrixPin(signedReport, signed.Report)}}
	in.frozen = &Frozen{Rules: PolicyRules(), Baseline: FrozenBaseline{
		Active: FrozenActiveBaseline{Rel: matrixSigned, Report: memberOf(signed.Report), Golden: memberOf(signed.Golden), Dump: Member{Size: 1, SHA256: signedReport.DumpSHA256}},
		Pools:  map[string]FrozenPoolInputs{},
	}}
	versions := [][2]string{{"fw-a", "1"}}
	for i, name := range m.names {
		versions = append(versions, [2]string{"fw-b", strconv.Itoa(i + 1)})
		baselineReport, baseline := m.release(t, m.rel(name, "baseline"), name)
		trialReport, trial := m.release(t, m.rel(name, "trial"), name)
		sidecar := succeed(t, signed, &trialReport, &trial)
		if m.scored != nil {
			succeed(t, signed, &baselineReport, &baseline)
		}
		in.pools = append(in.pools, ComparisonPool{Name: name, Baseline: baseline, Trial: trial, Sidecar: sidecar})
		in.pins = append(in.pins, matrixPin(baselineReport, baseline.Report), matrixPin(trialReport, trial.Report))
		in.frozen.Pools = append(in.frozen.Pools, FrozenPool{Name: name, Baseline: FrozenPoolRelease{Rel: baselineReport.Release}, Trial: FrozenPoolRelease{Rel: trialReport.Release}, Versions: append([][2]string{}, versions...)})
		in.frozen.Baseline.Pools[name] = FrozenPoolInputs{Golden: memberOf(baseline.Golden), MappedCasesSHA256: build.RecipeSHA256(m.cases[name]), CaseCounts: build.CountGoldenCases(m.cases[name])}
	}
	return in
}

func (in matrixInputs) compare(t *testing.T) []ComparisonRow {
	t.Helper()
	rows, err := CompareReleases(in.frozen, in.signed, in.pools)
	require.NoError(t, err)
	return rows
}

func rowName(row ComparisonRow) string {
	return row.Kind + " " + row.Before.Release + " " + row.After.Release
}
