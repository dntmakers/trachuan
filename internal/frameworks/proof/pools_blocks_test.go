//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestComparePoolRows_RequiresNullBlocksInTheBasePool(t *testing.T) {
	for _, tc := range []struct {
		name string
		rels []string
		want map[string]string
	}{
		{"no blocks", nil, map[string]string{}},
		{"signed release", []string{activeRel}, map[string]string{activeRel + ":20990111": CodeControl}},
		{"both sides of the signed edge", []string{activeRel, "20990111"}, map[string]string{activeRel + ":20990111": CodeControl, "20990111:20990112": CodeControl, "20990111:20990113": CodeControl}},
		{"base trial", []string{"20990112"}, map[string]string{"20990111:20990112": CodeControl, "20990112:20990114": CodeControl}},
		{"larger pool", []string{twoRel, "20990113", "20990114"}, map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, releases := poolReplay(t)
			change := map[string]func(*PoolSnapshot){}
			for _, rel := range tc.rels {
				change[rel] = func(s *PoolSnapshot) { s.BodyBlocks = true }
			}
			rows := poolRows(t, releases, change)
			for i, row := range rows {
				raw, err := json.Marshal(row)
				require.NoError(t, err)
				rows[i], err = DecodePoolRow(bytes.NewReader(raw))
				require.NoError(t, err)
			}
			gates, err := ComparePoolRows(f, rows)
			require.NoError(t, err)
			failed := map[string]string{}
			for _, gate := range gates {
				if !gate.Pass {
					failed[gate.Key] = gate.Reason
				}
			}
			require.Equal(t, tc.want, failed)
		})
	}
}
