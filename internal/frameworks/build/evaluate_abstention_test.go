package build

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func pairedRows() []CaseResult {
	rows := []CaseResult{pairedCaseFixture("p", 1, 1), pairedCaseFixture("l", 1, 1), pairedCaseFixture("n", 0, 0)}
	rows[1].Access = "licensed"
	rows[2].Negative = true
	rows[2].Target = ""
	for i, c := range rows {
		for _, set := range []string{"public", "licensed"} {
			for mode, o := range c.CaseSets[set] {
				o.Abstention = "answered"
				if i == 2 {
					delete(c.CaseSets[set], "filtered")
					if mode == "filtered" {
						continue
					}
					o.Miss = false
				}
				c.CaseSets[set][mode] = o
			}
		}
	}
	return rows
}

func TestPairedAbstention_GatesBySet(t *testing.T) {
	for _, tc := range []struct {
		name string
		pass bool
	}{{"same", true}, {"public", false}, {"licensed", false}, {"offset", true}, {"excluded", true}, {"missing", false}, {"error", false}, {"unknown", false}, {"rejected", false}, {"retargeted", false}, {"new", false}, {"absent", false}} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := pairedRows(), pairedRows()
			change := func(i int, set, mode string) {
				o := after[i].CaseSets[set][mode]
				o.Abstention = "abstained"
				after[i].CaseSets[set][mode] = o
			}
			switch tc.name {
			case "public":
				change(0, "public", "open")
			case "licensed":
				change(1, "licensed", "open")
			case "offset":
				change(0, "public", "open")
				change(0, "public", "filtered")
				change(2, "public", "open")
			case "excluded":
				delete(before[1].CaseSets, "public")
			case "missing":
				delete(before[2].CaseSets["licensed"], "open")
			case "error":
				after[0].CaseSets["licensed"]["filtered"] = CaseOutcome{Error: true}
			case "unknown":
				after[2].CaseSets["public"]["open"] = CaseOutcome{}
			case "rejected":
				before[2].Adjudication = "rejected"
			case "retargeted":
				after[0].Target = "other"
			case "new":
				after[2].ID = "new"
			case "absent":
				before = nil
			}
			h := digest(nil)
			prev := previousReport{Cases: before, CaseFileSHA256: h}
			report := EvaluationReport{CaseFileSHA256: h, EvaluationResult: EvaluationResult{Cases: after}, Previous: &previousReference{}}
			result := pairedAbstention(&snapshotParseInputs{}, prev, report, nil)
			require.Equal(t, tc.pass, result.Pass)
			if tc.name == "offset" {
				require.Len(t, result.Sets["public"].Flips, 3)
				require.Empty(t, result.Sets["licensed"].Flips)
			}
		})
	}
}

func TestPairedAbstention_FrozenEvidence(t *testing.T) {
	csv := []byte("id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\np,private-p,,,,false,false,,accepted,\nl,private-l,,,,false,false,,accepted,\nn,private-n,,,,true,false,,accepted,\n")
	before := previousReport{Cases: pairedRows(), CaseFileSHA256: digest(csv)}
	r := EvaluationReport{CaseFileSHA256: digest(nil), EvaluationResult: EvaluationResult{Cases: pairedRows()}, Previous: &previousReference{}}
	cases := []GoldenCase{{ID: "p", Question: "private-p"}, {ID: "l", Question: "private-l"}, {ID: "n", Question: "private-n"}}
	frozen := &snapshotParseInputs{loaded: map[string]bool{previousGoldenInput: true}, outputs: map[string]string{}, files: map[string][]byte{}}
	for _, raw := range [][]byte{nil, []byte("mismatch"), csv} {
		frozen.files[previousGoldenInput] = raw
		frozen.outputs[previousGoldenInput] = digest(raw)
		out := pairedAbstention(frozen, before, r, cases)
		require.Equal(t, len(raw) == len(csv), out.Pass)
		if !out.Pass {
			require.NotEmpty(t, out.Reason)
		}
	}
	cases[0].Question += " "
	out := pairedAbstention(frozen, before, r, cases)
	require.False(t, out.Pass)
	dir := t.TempDir()
	require.NoError(t, writeJSON(dir, pairedAbstentionOutput, out))
	path := filepath.Join(dir, pairedAbstentionOutput)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), "private-")
	data, err = json.Marshal(r)
	require.NoError(t, err)
	require.NotContains(t, string(data), "flips")
}

func TestPreviousGolden_OptionalBoundInput(t *testing.T) {
	work := t.TempDir()
	rel := "20990101"
	gold := []byte("invented")
	p := filepath.Join(work, rel, "snapshot", "trachuan", "golden.csv")
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0700))
	require.NoError(t, os.WriteFile(p, gold, 0600))
	raw, err := previousGolden(work, rel, digest(gold))
	require.NoError(t, err)
	require.Equal(t, gold, raw)
	raw, err = previousGolden(work, rel, digest(nil))
	require.NoError(t, err)
	require.Nil(t, raw)
	require.NoError(t, os.Rename(p, p+".old"))
	raw, err = previousGolden(work, rel, digest(gold))
	require.NoError(t, err)
	require.Nil(t, raw)
	require.NoError(t, os.Symlink(p+".old", p))
	_, err = previousGolden(work, rel, digest(gold))
	require.Error(t, err)
}
