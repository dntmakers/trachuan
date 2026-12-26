//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestComparePoolRows_ComparesTheRecipesOfEveryPool(t *testing.T) {
	recipes := func(schema, parse int) func(*PoolSnapshot) {
		return func(s *PoolSnapshot) { s.SchemaVersion, s.ParseVersion = schema, parse }
	}
	blocks := func(hash string) func(*PoolSnapshot) {
		return func(s *PoolSnapshot) {
			recipes(3, 8)(s)
			s.BodyBlocks = true
			s.Controls[0].Hash = strings.Repeat(hash, 64)
		}
	}
	type change map[string]func(*PoolSnapshot)
	seven, eight := recipes(2, 7), recipes(3, 8)
	rels := []string{activeRel, twoRel, "20990111", "20990112", "20990113", "20990114"}
	for _, tc := range []struct {
		name string
		all  func(*PoolSnapshot)
		rows change
		want map[string]string
	}{
		{"one recipe", seven, nil, map[string]string{}},
		{"signed schema 2 release", eight, change{activeRel: seven}, map[string]string{}},
		{"signed release of an earlier parse", eight, change{activeRel: recipes(2, 5)}, map[string]string{}},
		{"signed release of an earlier parse and schema 2 pools", seven, change{activeRel: recipes(2, 6)}, map[string]string{}},
		{"stale recorded run", eight, change{activeRel: seven, twoRel: seven}, map[string]string{twoRel + ":20990113": CodeControl}},
		{"stale parse of a recorded run", seven, change{twoRel: recipes(2, 6)}, map[string]string{twoRel + ":20990113": CodeControl}},
		{"stale trial", eight, change{"20990112": seven}, map[string]string{"20990111:20990112": CodeControl, "20990112:20990114": CodeControl}},
		{"stale larger pool", eight, change{"20990113": seven}, map[string]string{twoRel + ":20990113": CodeControl, "20990113:20990114": CodeControl, "20990111:20990113": CodeControl}},
		{"signed schema 3 release over a schema 2 base", seven, change{activeRel: eight}, map[string]string{activeRel + ":20990111": CodeControl}},
		{"signed schema 2 release over a marked base", blocks("a"), change{activeRel: seven}, map[string]string{activeRel + ":20990111": CodeControl}},
		{"signed schema 3 release with the same marks", blocks("b"), nil, map[string]string{}},
		{"signed schema 3 release with other marks", blocks("b"), change{activeRel: blocks("c")}, map[string]string{activeRel + ":20990111": CodeControl}},
		{"signed schema 3 release without marks", blocks("b"), change{activeRel: eight}, map[string]string{activeRel + ":20990111": CodeControl}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, releases := poolReplay(t)
			changes := map[string]func(*PoolSnapshot){}
			for _, rel := range rels {
				changes[rel] = tc.all
				if edit := tc.rows[rel]; edit != nil {
					changes[rel] = edit
				}
			}
			rows := poolRows(t, releases, changes)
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

func TestPoolRow_RefusesUnlistedRecipes(t *testing.T) {
	_, releases := poolReplay(t)
	for _, tc := range []struct {
		name          string
		schema, parse int
		blocks, valid bool
	}{
		{"schema 2", 2, 7, false, true},
		{"schema 3", 3, 8, false, true},
		{"schema 3 with marks", 3, 8, true, true},
		{"schema 2 with marks", 2, 7, true, false},
		{"schema 2 with parse 8", 2, 8, false, false},
		{"schema 3 with parse 7", 3, 7, false, false},
		{"unknown parse", 3, 9, false, false},
		{"no recipes", 0, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := poolSnapshotOf("fw-a")
			row, err := NewPoolRow(releases[0], poolRuntime, snapshot)
			require.NoError(t, err)
			row.Snapshot.SchemaVersion, row.Snapshot.ParseVersion, row.Snapshot.BodyBlocks = tc.schema, tc.parse, tc.blocks
			_, err = NewPoolRow(releases[0], poolRuntime, row.Snapshot)
			raw, marshalErr := json.Marshal(row)
			require.NoError(t, marshalErr)
			_, decodeErr := DecodePoolRow(bytes.NewReader(raw))
			if tc.valid {
				require.NoError(t, err)
				require.NoError(t, decodeErr)
				return
			}
			require.Equal(t, CodeEvidence, Code(err))
			require.Equal(t, CodeEvidence, Code(decodeErr))
		})
	}
}
