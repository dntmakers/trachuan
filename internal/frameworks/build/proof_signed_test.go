//go:build frameworksproof

package build

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const signedGoldenHeader = "id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\n"

func signedCaseFixture(t *testing.T, change func(*EvaluationReport)) (string, []byte) {
	t.Helper()
	golden := signedGoldenHeader +
		"p,invented positive,fw-beta,latest,A-2,false,false,,accepted,\n" +
		"o,invented outside,fw-gone,v9,Z-1,false,false,,accepted,\n" +
		"n,invented negative,absent,,,true,false,,unverified,\n"
	var report EvaluationReport
	report.Cases = []CaseResult{
		{ID: "p", Adjudication: "accepted", Target: "fw:fw-beta:v1#A-2", Code: "fw-beta", Version: "v1", Access: "free"},
		{ID: "o", Adjudication: "out_of_release", Code: "fw-gone", Version: "v9"},
		{ID: "n", Adjudication: "unverified", Code: "absent", Negative: true},
	}
	if change != nil {
		change(&report)
	}
	raw, err := json.Marshal(report)
	require.NoError(t, err)
	return golden, raw
}

func TestReadProofSignedCases_JoinsQuestionsToTheReport(t *testing.T) {
	golden, report := signedCaseFixture(t, nil)
	signed, err := ReadProofSignedCases([]byte(golden), report)
	require.NoError(t, err)
	require.Len(t, signed.Report.Cases, 3)
	require.Equal(t, report, signed.ReportRaw)
	require.Equal(t, golden, string(signed.Golden))
	require.Equal(t, []GoldenCase{
		{ID: "p", Question: "invented positive", Code: "fw-beta", Version: "v1", Target: "fw:fw-beta:v1#A-2", Access: "free", Adjudication: "accepted"},
		{ID: "o", Question: "invented outside", Code: "fw-gone", Version: "v9", Adjudication: "out_of_release"},
		{ID: "n", Question: "invented negative", Code: "absent", Negative: true, Adjudication: "unverified"},
	}, signed.Cases)
}

func TestReadProofSignedCases_RefusesUnequalRosters(t *testing.T) {
	for _, tc := range []struct {
		name   string
		golden func(string) string
		report func(*EvaluationReport)
	}{
		{"missing report row", nil, func(r *EvaluationReport) { r.Cases = r.Cases[:2] }},
		{"extra report row", nil, func(r *EvaluationReport) { r.Cases = append(r.Cases, CaseResult{ID: "x"}) }},
		{"order", nil, func(r *EvaluationReport) { r.Cases[0], r.Cases[1] = r.Cases[1], r.Cases[0] }},
		{"sign", nil, func(r *EvaluationReport) { r.Cases[0].Negative = true }},
		{"adjudication", nil, func(r *EvaluationReport) { r.Cases[0].Adjudication = "rejected" }},
		{"negative outside the release", nil, func(r *EvaluationReport) { r.Cases[2].Adjudication = "out_of_release" }},
		{"code", nil, func(r *EvaluationReport) { r.Cases[0].Code = "fw-alpha" }},
		{"target of another framework", nil, func(r *EvaluationReport) { r.Cases[0].Target = "fw:fw-alpha:v1#A-2" }},
		{"target outside the release", nil, func(r *EvaluationReport) { r.Cases[1].Target = "fw:fw-gone:v9#Z-1" }},
		{"missing target", nil, func(r *EvaluationReport) { r.Cases[0].Target = "" }},
		{"empty question", func(s string) string { return strings.Replace(s, "invented positive", "", 1) }, nil},
		{"duplicate id", func(s string) string { return strings.Replace(s, "\no,", "\np,", 1) }, func(r *EvaluationReport) { r.Cases[1].ID = "p" }},
		{"header", func(s string) string { return strings.Replace(s, "question", "text", 1) }, nil},
		{"abstention label", func(s string) string { return strings.Replace(s, ",,,true,", ",,,maybe,", 1) }, nil},
		{"short row", func(s string) string { return s + "z,invented\n" }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			golden, report := signedCaseFixture(t, tc.report)
			if tc.golden != nil {
				golden = tc.golden(golden)
			}
			signed, err := ReadProofSignedCases([]byte(golden), report)
			require.Equal(t, "binding", ProofFailureCode(err))
			require.Empty(t, signed)
		})
	}
	_, err := ReadProofSignedCases([]byte(signedGoldenHeader), []byte(`{`))
	require.Equal(t, "binding", ProofFailureCode(err))
}
