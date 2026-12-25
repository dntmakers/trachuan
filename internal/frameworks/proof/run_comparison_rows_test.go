//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/exactjson"
	"github.com/stretchr/testify/require"
)

func editJSON(t *testing.T, raw []byte, edit func(map[string]any)) []byte {
	t.Helper()
	var value map[string]any
	require.NoError(t, json.Unmarshal(raw, &value))
	edit(value)
	canonical, err := exactjson.CanonicalJSON(matrixJSON(t, value))
	require.NoError(t, err)
	return canonical
}

func jsonAt(value map[string]any, path string) (map[string]any, string) {
	keys := strings.Split(path, ".")
	for _, key := range keys[:len(keys)-1] {
		value = value[key].(map[string]any)
	}
	return value, keys[len(keys)-1]
}

func putJSON(path string, replacement any) func(map[string]any) {
	return func(row map[string]any) {
		parent, key := jsonAt(row, path)
		parent[key] = replacement
	}
}

func dropJSON(path string) func(map[string]any) {
	return func(row map[string]any) {
		parent, key := jsonAt(row, path)
		delete(parent, key)
	}
}

func both(edits ...func(map[string]any)) func(map[string]any) {
	return func(row map[string]any) {
		for _, edit := range edits {
			edit(row)
		}
	}
}

func TestDecodeComparisons_ClosesEveryRow(t *testing.T) {
	const last = 8
	m := newMatrix()
	m.cases["two"][0].Question = "private-changed"
	in := m.inputs(t)
	encoded, err := EncodeComparisons(in.compare(t))
	require.NoError(t, err)
	lines := bytes.SplitAfter(bytes.TrimSuffix(encoded, []byte("\n")), []byte("\n"))
	require.Len(t, lines, 9)
	lines[last] = append(lines[last], '\n')
	const changed = 4
	require.Contains(t, string(lines[changed]), `"reason":"paired_abstention"`)
	empty := map[string]any{}
	var complete map[string]any
	require.NoError(t, json.Unmarshal(lines[0], &complete))
	pairedSets, _ := jsonAt(complete, "paired_abstention.case_sets.public")
	rankSet, _ := jsonAt(complete, "previous_diff.case_sets.public.modes")
	filterSet, _ := jsonAt(complete, "filter.public.pass")
	for _, tc := range []struct {
		name, code string
		line       int
		edit       func(map[string]any)
	}{
		{"version", CodeEvidence, 0, putJSON("version", 2)},
		{"pass", CodeEvidence, 0, putJSON("pass", false)},
		{"reason", CodeEvidence, 0, putJSON("reason", CodeFilter)},
		{"passed gate failure", CodeEvidence, changed, both(putJSON("pass", true), putJSON("reason", ""))},
		{"other gate reason", CodeEvidence, changed, putJSON("reason", CodePairedRank)},
		{"unknown field", CodeInputChanged, 0, putJSON("extra", 1)},
		{"unknown nested field", CodeInputChanged, 0, putJSON("filter.public.extra", 1)},
		{"missing nested field", CodeInputChanged, 0, dropJSON("filter.public.gains")},
		{"null filter list", CodeEvidence, 0, putJSON("filter.public.losses", nil)},
		{"null case list", CodeEvidence, 0, putJSON("previous_diff.case_sets.public.modes.open.case_ids", nil)},
		{"null flips", CodeEvidence, 0, putJSON("paired_abstention.case_sets.public.flips", nil)},
		{"null changes", CodeEvidence, 0, putJSON("changes.target", nil)},
		{"null membership list", CodeEvidence, 0, putJSON("changes.membership.public", nil)},
		{"null membership", CodeEvidence, 0, putJSON("changes.membership", nil)},
		{"empty membership", CodeEvidence, 0, putJSON("changes.membership", empty)},
		{"partial membership", CodeEvidence, 0, dropJSON("changes.membership.licensed")},
		{"extra membership", CodeEvidence, 0, putJSON("changes.membership.other", []any{})},
		{"renamed membership", CodeEvidence, 0, both(dropJSON("changes.membership.public"), putJSON("changes.membership.other", []any{}))},
		{"empty filter", CodeEvidence, 0, putJSON("filter", empty)},
		{"partial filter", CodeEvidence, 0, dropJSON("filter.public")},
		{"extra filter", CodeEvidence, 0, putJSON("filter.other", filterSet)},
		{"filter loss marked passed", CodeEvidence, 0, putJSON("filter.public.losses", []any{"free-a"})},
		{"diff status", CodeEvidence, 0, putJSON("previous_diff.status", "not_applicable")},
		{"diff verdict", CodeEvidence, 0, putJSON("previous_diff.pass", false)},
		{"diff reason", CodeEvidence, 0, putJSON("previous_diff.reason", "other")},
		{"empty rank sets", CodeEvidence, 0, putJSON("previous_diff.case_sets", empty)},
		{"partial rank sets", CodeEvidence, 0, dropJSON("previous_diff.case_sets.licensed")},
		{"extra rank set", CodeEvidence, 0, putJSON("previous_diff.case_sets.other", rankSet)},
		{"extra rank mode", CodeEvidence, 0, putJSON("previous_diff.case_sets.public.modes.other", rankSet["modes"].(map[string]any)["open"])},
		{"empty rank modes", CodeEvidence, 0, putJSON("previous_diff.case_sets.public.modes", empty)},
		{"partial rank modes", CodeEvidence, 0, dropJSON("previous_diff.case_sets.licensed.modes.filtered")},
		{"rank caller", CodeEvidence, 0, putJSON("previous_diff.case_sets.public.caller", "full")},
		{"lost hit marked passed", CodeEvidence, 0, putJSON("previous_diff.case_sets.public.modes.open.lost_hits", []any{"free-a"})},
		{"no pairs marked passed", CodeEvidence, 0, putJSON("previous_diff.case_sets.public.modes.open.case_ids", []any{})},
		{"abstention version", CodeEvidence, 0, putJSON("paired_abstention.version", 2)},
		{"empty abstention sets", CodeEvidence, 0, putJSON("paired_abstention.case_sets", empty)},
		{"empty abstention sets with another reason", CodeEvidence, changed, both(
			putJSON("paired_abstention.reason", "Incomplete frozen question evidence."), putJSON("previous_diff.reason", "Incomplete frozen question evidence."))},
		{"empty abstention sets marked passed", CodeEvidence, changed, both(
			putJSON("paired_abstention.pass", true), putJSON("previous_diff.pass", true), putJSON("previous_diff.reason", ""), putJSON("pass", true), putJSON("reason", ""))},
		{"question reason without a change", CodeEvidence, changed, putJSON("changes.question", []any{})},
		{"question change without the reason", CodeEvidence, 0, putJSON("changes.question", []any{"free-a"})},
		{"partial abstention sets", CodeEvidence, 0, dropJSON("paired_abstention.case_sets.public")},
		{"extra abstention set", CodeEvidence, 0, putJSON("paired_abstention.case_sets.other", pairedSets["public"])},
		{"changed question with scored sets", CodeEvidence, changed, putJSON("paired_abstention.case_sets", pairedSets)},
		{"abstention reason on a pass", CodeEvidence, 0, both(putJSON("paired_abstention.reason", "other"), putJSON("previous_diff.reason", "other"))},
		{"failed abstention set in a pass", CodeEvidence, 0, both(putJSON("paired_abstention.case_sets.public.pass", false), putJSON("paired_abstention.case_sets.public.reason", "other"))},
		{"abstention set reason on a pass", CodeEvidence, 0, putJSON("paired_abstention.case_sets.public.reason", "other")},
		{"abstention set without previous rates", CodeEvidence, 0, putJSON("paired_abstention.case_sets.public.previous", nil)},
		{"abstention set without positives", CodeEvidence, 0, putJSON("paired_abstention.case_sets.public.positives", 0)},
		{"abstention verdict", CodeEvidence, 0, putJSON("paired_abstention.pass", false)},
		{"abstention set verdict", CodeEvidence, 0, putJSON("paired_abstention.case_sets.public.pass", false)},
		{"abstention set without rates", CodeEvidence, 0, putJSON("paired_abstention.case_sets.public.current", nil)},
		{"abstention set without negatives", CodeEvidence, 0, putJSON("paired_abstention.case_sets.public.negatives", 0)},
		{"side recipe", CodeEvidence, 0, putJSON("after.recipe_sha256", sum(nil))},
		{"side dump", CodeEvidence, 0, putJSON("before.dump_sha256", sum(nil))},
		{"side CSV", CodeEvidence, 0, putJSON("after.case_file_sha256", sum(nil))},
		{"side report", CodeEvidence, 0, putJSON("before.report_sha256", sum(nil))},
		{"side verdict", CodeEvidence, 0, putJSON("before.quality_pass", false)},
		{"unknown pair", CodeEvidence, last, putJSON("after.release", "20990119")},
		{"unknown kind", CodeEvidence, last, putJSON("kind", "trial_other")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := slices.Clone(lines)
			edited[tc.line] = append(editJSON(t, lines[tc.line], tc.edit), '\n')
			require.NotEqual(t, string(lines[tc.line]), string(edited[tc.line]))
			rows, decodeErr := DecodeComparisons(bytes.NewReader(slices.Concat(edited...)), in.frozen, in.pins)
			require.Equal(t, tc.code, Code(decodeErr))
			require.Nil(t, rows)
		})
	}
	for name, tc := range map[string]struct {
		code  string
		lines [][]byte
	}{
		"empty":       {CodeEvidence, nil},
		"missing row": {CodeEvidence, lines[1:]},
		"duplicate":   {CodeInputChanged, slices.Insert(slices.Clone(lines), 1, lines[0])},
		"unordered":   {CodeInputChanged, append(slices.Clone(lines[1:]), lines[0])},
		"oversized":   {CodeInputChanged, [][]byte{bytes.Repeat([]byte("a"), maxComparisonLine+2)}},
	} {
		rows, decodeErr := DecodeComparisons(bytes.NewReader(slices.Concat(tc.lines...)), in.frozen, in.pins)
		require.Equal(t, tc.code, Code(decodeErr), name)
		require.Nil(t, rows, name)
	}
}

func TestDecodeComparisons_RefusesForeignTextAndNegativeCounts(t *testing.T) {
	m := newMatrix()
	m.set("20990116", "negative-a", "licensed", "open", matrixAnswer)
	in := m.inputs(t)
	encoded, err := EncodeComparisons(in.compare(t))
	require.NoError(t, err)
	lines := bytes.SplitAfter(encoded, []byte("\n"))
	const failed = 2
	line := bytes.TrimSuffix(lines[failed], []byte("\n"))
	require.Contains(t, string(line), `"licensed paired abstention: Open balanced accuracy declined."`)
	decode := func(edit func(map[string]any)) ([]ComparisonRow, error) {
		edited := slices.Clone(lines)
		edited[failed] = append(editJSON(t, line, edit), '\n')
		return DecodeComparisons(bytes.NewReader(slices.Concat(edited...)), in.frozen, in.pins)
	}
	rows, err := decode(func(map[string]any) {})
	require.NoError(t, err)
	require.Len(t, rows, 9)
	const (
		set    = "paired_abstention.case_sets.licensed."
		public = "paired_abstention.case_sets.public."
		mode   = "previous_diff.case_sets.public.modes.open."
	)
	reason := func(text string) func(map[string]any) {
		return both(putJSON("paired_abstention.reason", text), putJSON("previous_diff.reason", text))
	}
	flip := func(key, value string) func(map[string]any) {
		return func(row map[string]any) {
			sets, _ := jsonAt(row, set+"flips")
			sets["flips"].([]any)[0].(map[string]any)[key] = value
		}
	}
	bothFail := both(putJSON(public+"pass", false), putJSON(public+"reason", "Missing paired class."))
	rows, err = decode(both(bothFail, reason("public paired abstention: Missing paired class.")))
	require.NoError(t, err)
	require.Len(t, rows, 9)
	edits := map[string]func(map[string]any){
		"reason of the later set": bothFail,
		"reason":                  reason("private-question"),
		"reason suffix":           reason("licensed paired abstention: Open balanced accuracy declined. private-question"),
		"reason of other set":     reason("public paired abstention: Open balanced accuracy declined."),
		"set reason":              both(putJSON(set+"reason", "private-question"), reason("licensed paired abstention: private-question")),
		"set reason only":         putJSON(set+"reason", "Missing paired class."),
		"positives":               putJSON(set+"positives", -1),
		"negatives":               putJSON(set+"negatives", -1),
		"passed positives":        putJSON(public+"positives", -1),
		"passed negatives":        putJSON(public+"negatives", -1),
		"flip class":              flip("class", "private-question"),
		"flip mode":               flip("mode", "private-question"),
		"flip direction":          flip("direction", "private-question"),
		"positive flip mode":      both(flip("class", "positive"), flip("mode", "private-question")),
		"gains":                   putJSON("filter.public.gains", -1),
	}
	for _, metric := range []string{"previous_recall_at_8", "current_recall_at_8", "previous_mrr_at_8", "current_mrr_at_8"} {
		edits[metric+" noise"] = putJSON(mode+metric+".noise", "private-question")
		edits[metric+" status"] = putJSON(mode+metric+".status", "private-question")
		edits[metric+" status without a value"] = putJSON(mode+metric+".value", nil)
		edits[metric+" value without a status"] = putJSON(mode+metric+".status", "unavailable")
		edits[metric+" numerator"] = putJSON(mode+metric+".numerator", -1)
		edits[metric+" denominator"] = putJSON(mode+metric+".denominator", -1)
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			rows, err := decode(edit)
			require.Equal(t, CodeEvidence, Code(err))
			require.Nil(t, rows)
		})
	}
}

func TestDecodeComparisons_BindsPins(t *testing.T) {
	in := newMatrix().inputs(t)
	encoded, err := EncodeComparisons(in.compare(t))
	require.NoError(t, err)
	rows, err := DecodeComparisons(bytes.NewReader(encoded), in.frozen, in.pins)
	require.NoError(t, err)
	require.Len(t, rows, 9)
	for name, edit := range map[string]func([]ComparisonSide) []ComparisonSide{
		"missing":        func(p []ComparisonSide) []ComparisonSide { return p[1:] },
		"extra":          func(p []ComparisonSide) []ComparisonSide { return append(p, ComparisonSide{Release: "20990119"}) },
		"duplicate":      func(p []ComparisonSide) []ComparisonSide { p[1] = p[2]; return p },
		"repeated":       func(p []ComparisonSide) []ComparisonSide { return append(p, p[1]) },
		"unknown":        func(p []ComparisonSide) []ComparisonSide { p[1].Release = "20990119"; return p },
		"signed report":  func(p []ComparisonSide) []ComparisonSide { p[0].ReportSHA256 = sum(nil); return p },
		"signed dump":    func(p []ComparisonSide) []ComparisonSide { p[0].DumpSHA256 = sum(nil); return p },
		"signed CSV":     func(p []ComparisonSide) []ComparisonSide { p[0].CaseFileSHA256 = sum(nil); return p },
		"signed verdict": func(p []ComparisonSide) []ComparisonSide { p[0].QualityPass = false; return p },
		"pool CSV":       func(p []ComparisonSide) []ComparisonSide { p[3].CaseFileSHA256 = sum(nil); return p },
		"recipe":         func(p []ComparisonSide) []ComparisonSide { p[3].RecipeSHA256 = ""; return p },
		"dump":           func(p []ComparisonSide) []ComparisonSide { p[3].DumpSHA256 = "other"; return p },
		"report":         func(p []ComparisonSide) []ComparisonSide { p[3].ReportSHA256 = ""; return p },
	} {
		rows, err = DecodeComparisons(bytes.NewReader(encoded), in.frozen, edit(slices.Clone(in.pins)))
		require.Equal(t, CodeBinding, Code(err), name)
		require.Nil(t, rows, name)
	}
}
