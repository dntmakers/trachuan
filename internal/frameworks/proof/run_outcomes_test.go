//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func outcomeCases() []build.GoldenCase {
	return append(matrixCases(),
		build.GoldenCase{ID: "rejected-a", Question: "private-rejected-a", Code: "fw-a", Version: "1", Adjudication: "rejected"},
		build.GoldenCase{ID: "unverified-a", Question: "private-unverified-a", Code: "fw-a", Version: "1", Target: "fw:fw-a:1#A", Access: "free", Adjudication: "unverified"})
}

func outcomeControls() []build.Control {
	parent := "A"
	return []build.Control{
		{Code: "fw-a", Version: "1", Citation: "A"}, {Code: "fw-a", Version: "1", Citation: "B", Parent: &parent},
		{Code: "fw-b", Version: "1", Citation: "A"},
	}
}

func outcomeRelease(rel string) ReplayRelease {
	return ReplayRelease{Binding: ReleaseBinding{Rel: rel}, Cases: outcomeCases(), Controls: outcomeControls()}
}

func outcomeScores(t *testing.T, release ReplayRelease, engine retentionEngine) []build.CaseResult {
	t.Helper()
	scored, err := evaluate.ScoreProofCases(t.Context(), engine, release.Cases, release.Controls, func(ctx context.Context, _ build.GoldenCase) context.Context { return ctx })
	require.NoError(t, err)
	return scored
}

func answered(caller, question, mode string) (serve.Response, error) {
	switch {
	case strings.HasPrefix(question, "private-negative"):
		return serve.Response{Abstain: true}, nil
	case question == "private-licensed-a" && caller == "":
		return serve.Response{Abstain: true}, nil
	case question == "private-licensed-a":
		return serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-b:1#A"}}}, nil
	}
	return retained(caller, question, mode)
}

func outcomeLines(t *testing.T) ([][]byte, []ReplayRelease) {
	t.Helper()
	releases := []ReplayRelease{outcomeRelease("20990112"), outcomeRelease("20990111")}
	rows := []OutcomeRow{}
	for _, release := range releases {
		added, err := NewOutcomeRows(release, outcomeScores(t, release, answered))
		require.NoError(t, err)
		require.Len(t, added, 6)
		rows = append(rows, added...)
	}
	encoded, err := EncodeOutcomes(rows)
	require.NoError(t, err)
	decoded, err := DecodeOutcomes(bytes.NewReader(encoded), releases)
	require.NoError(t, err)
	require.Equal(t, slices.Concat(rows[6:], rows[:6]), decoded)
	lines := bytes.SplitAfter(encoded, []byte("\n"))
	require.Len(t, lines, 13)
	return lines[:12], releases
}

const (
	outcomeFreeA = iota
	outcomeFreeB
	outcomeLicensed
	outcomeNegative
	_
	outcomeUnverified
)

func TestOutcomeRow_KeepsEveryScoredField(t *testing.T) {
	lines, _ := outcomeLines(t)
	outcome := func(hits, current string, miss, near, rank string) string {
		return `{"abstention":"answered","current_version_hits":` + current + `,"error":false,"framework_hits":` + hits + `,"miss":` + miss + `,"near_hits":[` + near + `],"rank":` + rank + `}`
	}
	found := outcome("2", "2", "false", `{"handle":"fw:fw-a:1#B","kind":"child","rank":2}`, "1")
	modes := `{"filtered":` + found + `,"open":` + found + `}`
	require.Equal(t, `{"access":"free","adjudication":"accepted","callers":{"free-only":`+modes+`,"full":`+modes+`},"case_id":"free-a","case_sets":{"licensed":`+modes+`,"public":`+modes+`},"filter":{"licensed":"pass","public":"pass"},"framework_code":"fw-a","framework_version":"1","negative":false,"release":"20990111","target":"fw:fw-a:1#A","version":1}`+"\n", string(lines[outcomeFreeA]))
	require.Contains(t, string(lines[outcomeNegative]), `"access":""`)
	for _, line := range lines {
		require.NotContains(t, string(line), "private-")
		require.NotContains(t, string(line), "rejected")
	}
}

func TestDecodeOutcomes_ClosesEveryRow(t *testing.T) {
	lines, releases := outcomeLines(t)
	everywhere := func(field string, value any, callers ...string) func(map[string]any) {
		edits := []func(map[string]any){}
		for _, caller := range callers {
			for _, mode := range []string{"open", "filtered"} {
				edits = append(edits, putJSON(caller+"."+mode+"."+field, value))
			}
		}
		return both(edits...)
	}
	positive := []string{"callers.free-only", "callers.full", "case_sets.public", "case_sets.licensed"}
	negative := both(putJSON("callers.full.open.framework_hits", 1), putJSON("case_sets.licensed.open.framework_hits", 1))
	refused := both(everywhere("error", true, positive...), everywhere("abstention", "error", positive...), everywhere("rank", 0, positive...), everywhere("miss", true, positive...),
		everywhere("framework_hits", 0, positive...), everywhere("current_version_hits", 0, positive...), everywhere("near_hits", []any{}, positive...))
	near := func(handle, kind string, rank int) func(map[string]any) {
		return everywhere("near_hits", []any{map[string]any{"handle": handle, "kind": kind, "rank": rank}}, positive...)
	}
	nears := func(ranks ...int) func(map[string]any) {
		hits := []any{}
		for _, rank := range ranks {
			hits = append(hits, map[string]any{"handle": "fw:fw-a:1#B", "kind": "child", "rank": rank})
		}
		return everywhere("near_hits", hits, positive...)
	}
	for _, tc := range []struct {
		name, code string
		line       int
		edit       func(map[string]any)
	}{
		{"version", CodeEvidence, 0, putJSON("version", 2)},
		{"release", CodeEvidence, 0, putJSON("release", "20990110")},
		{"case", CodeEvidence, 0, putJSON("case_id", "free")},
		{"adjudication", CodeEvidence, 0, putJSON("adjudication", "unverified")},
		{"target", CodeEvidence, 0, putJSON("target", "fw:fw-a:1#C")},
		{"code", CodeEvidence, 0, putJSON("framework_code", "fw-b")},
		{"framework version", CodeEvidence, 0, putJSON("framework_version", "2")},
		{"access", CodeEvidence, outcomeNegative, putJSON("access", "free")},
		{"polarity", CodeEvidence, 0, putJSON("negative", true)},
		{"missing caller", CodeEvidence, 0, dropJSON("callers.full")},
		{"unknown caller", CodeEvidence, 0, putJSON("callers.other", map[string]any{})},
		{"missing mode", CodeEvidence, outcomeUnverified, dropJSON("callers.full.filtered")},
		{"filtered negative", CodeEvidence, outcomeNegative, putJSON("callers.full.filtered", map[string]any{"abstention": "abstained", "current_version_hits": 0, "error": false, "framework_hits": 0, "miss": false, "near_hits": []any{}, "rank": 0})},
		{"missing case set", CodeEvidence, 0, dropJSON("case_sets.public")},
		{"licensed case in the public set", CodeEvidence, outcomeLicensed, putJSON("case_sets.public", map[string]any{})},
		{"case set differs from its caller", CodeEvidence, 0, putJSON("case_sets.public.open.current_version_hits", 1)},
		{"filter", CodeEvidence, 0, putJSON("filter.public", "fail")},
		{"rank without its miss", CodeEvidence, 0, everywhere("rank", 0, positive...)},
		{"rank beyond the limit", CodeEvidence, 0, everywhere("rank", 9, positive...)},
		{"unverified rank beyond the limit", CodeEvidence, outcomeUnverified, everywhere("rank", 9, positive...)},
		{"unverified error with a rank", CodeEvidence, outcomeUnverified, both(refused, everywhere("rank", 1, positive...), everywhere("miss", false, positive...))},
		{"unverified error with framework hits", CodeEvidence, outcomeUnverified, both(refused, everywhere("framework_hits", 1, positive...))},
		{"unverified error", "", outcomeUnverified, refused},
		{"unknown abstention", CodeEvidence, 0, everywhere("abstention", "refused", positive...)},
		{"null near hits", CodeEvidence, 0, everywhere("near_hits", nil, positive...)},
		{"near hit kind", CodeEvidence, 0, near("fw:fw-a:1#B", "sibling", 2)},
		{"near hit at the target rank", CodeEvidence, 0, near("fw:fw-a:1#B", "child", 1)},
		{"near hit beyond the limit", CodeEvidence, 0, near("fw:fw-a:1#B", "child", 9)},
		{"near hit without a handle", CodeEvidence, 0, near("", "child", 2)},
		{"near hits out of order", CodeEvidence, 0, nears(3, 2)},
		{"near hits at one rank", CodeEvidence, 0, nears(2, 2)},
		{"more near hits than framework hits", CodeEvidence, 0, nears(2, 3, 4)},
		{"near hits in order", "", 0, nears(2, 3)},
		{"negative with framework hits", CodeEvidence, outcomeNegative, negative},
		{"more current than framework hits", CodeEvidence, 0, everywhere("current_version_hits", 3, positive...)},
		{"framework hits beyond the limit", CodeEvidence, 0, everywhere("framework_hits", 9, positive...)},
		{"negative hits", CodeEvidence, 0, everywhere("current_version_hits", -1, positive...)},
		{"other near hit", "", 0, near("fw:fw-a:1#B", "parent", 3)},
		{"unknown field", CodeInputChanged, 0, putJSON("extra", 1)},
		{"unknown outcome field", CodeInputChanged, 0, putJSON("callers.full.open.extra", 1)},
		{"missing field", CodeInputChanged, 0, dropJSON("filter")},
		{"missing outcome field", CodeInputChanged, 0, dropJSON("callers.full.open.rank")},
		{"wrong type", CodeInputChanged, 0, putJSON("negative", "false")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := slices.Clone(lines)
			edited[tc.line] = append(editJSON(t, bytes.TrimSuffix(lines[tc.line], []byte("\n")), tc.edit), '\n')
			rows, err := DecodeOutcomes(bytes.NewReader(bytes.Join(edited, nil)), releases)
			require.Equal(t, tc.code, Code(err))
			require.Equal(t, tc.code != "", rows == nil)
		})
	}
}

func TestDecodeOutcomes_RequiresTheExactGrid(t *testing.T) {
	lines, releases := outcomeLines(t)
	for _, tc := range []struct {
		name, code string
		lines      [][]byte
	}{
		{"empty", CodeEvidence, nil},
		{"missing first", CodeEvidence, lines[1:]},
		{"missing last", CodeEvidence, lines[:11]},
		{"missing between", CodeEvidence, slices.Concat(lines[:5], lines[6:])},
		{"duplicate", CodeEvidence, slices.Concat(lines[:5], lines[4:])},
		{"unordered", CodeEvidence, slices.Concat([][]byte{lines[1], lines[0]}, lines[2:])},
		{"unterminated", CodeInputChanged, append(slices.Clone(lines[:11]), bytes.TrimSuffix(lines[11], []byte("\n")))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := DecodeOutcomes(bytes.NewReader(bytes.Join(tc.lines, nil)), releases)
			require.Equal(t, tc.code, Code(err))
			require.Nil(t, rows)
		})
	}
	for name, wanted := range map[string][]ReplayRelease{"no release": nil, "repeated release": {releases[0], releases[0]}} {
		t.Run(name, func(t *testing.T) {
			rows, err := DecodeOutcomes(bytes.NewReader(bytes.Join(lines, nil)), wanted)
			require.Equal(t, CodeInternal, Code(err))
			require.Nil(t, rows)
		})
	}
}

func TestNewOutcomeRows_RequiresTheScoredRoster(t *testing.T) {
	release := outcomeRelease("20990111")
	for name, edit := range map[string]func([]build.CaseResult) []build.CaseResult{
		"missing case": func(s []build.CaseResult) []build.CaseResult { return s[1:] },
		"other order":  func(s []build.CaseResult) []build.CaseResult { s[0], s[1] = s[1], s[0]; return s },
		"unscored accepted case": func(s []build.CaseResult) []build.CaseResult {
			s[0].Results = map[string]map[string]build.CaseOutcome{}
			return s
		},
		"scored rejected case": func(s []build.CaseResult) []build.CaseResult { s[5].Results = s[0].Results; return s },
		"changed case set":     func(s []build.CaseResult) []build.CaseResult { delete(s[0].CaseSets, "public"); return s },
		"changed filter":       func(s []build.CaseResult) []build.CaseResult { s[0].Filter["public"] = "fail"; return s },
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := NewOutcomeRows(release, edit(outcomeScores(t, release, answered)))
			require.Equal(t, CodeEvidence, Code(err))
			require.Nil(t, rows)
		})
	}
}
