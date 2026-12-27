//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const noTextBlocks = "release was not made with text blocks"

func recordParseSeven(t *testing.T, base string) {
	t.Helper()
	path := filepath.Join(base, "parse", "controls.jsonl")
	controls, err := os.ReadFile(path)
	require.NoError(t, err)
	plain := bytes.ReplaceAll(controls, []byte(",\"body_blocks\":null}\n"), []byte("}\n"))
	require.NotEqual(t, controls, plain)
	writePrivate(t, path, plain)
	replace := []string{sum(controls), sum(plain), `"version":8,`, `"version":7,`, "controls/2", "controls/1"}
	for _, step := range []string{"parse", "relate", "chunk", "embed"} {
		path = filepath.Join(base, step, "manifest.json")
		raw, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		changed := []byte(strings.NewReplacer(replace...).Replace(string(raw)))
		require.NotEqual(t, raw, changed, step)
		writePrivate(t, path, changed)
		if step == "parse" {
			replace = nil
		}
		replace = append(replace, sum(raw), sum(changed))
	}
}

func TestProofFreeze_RefusesARecordedRunMadeBeforeTextBlocks(t *testing.T) {
	for name, rel := range map[string]string{"two": twoRel, "eight": eightRel} {
		t.Run(name, func(t *testing.T) {
			f := newFreezeFixture(t)
			f.oldRels = append(f.oldRels, rel)
			f.buildOriginal(t, rel, poolCodes(name), false)
			_, _, _, err := verifyRecordedRun(t.Context(), f.work, f.env, rel, map[string]Member{}, map[string]FrozenEvidence{})
			require.NoError(t, err, "%v", errors.Unwrap(err))
			_, err = Freeze(t.Context(), f.env, f.pools)
			require.Equal(t, CodeFreeze, Code(err), "%v", errors.Unwrap(err))
			require.EqualError(t, errors.Unwrap(err), noTextBlocks)
		})
	}
}

func TestCheckFrozenRecipes_NeedsTextBlocksInEveryPool(t *testing.T) {
	f := newFreezeFixture(t)
	frozen := f.freeze(t)
	require.NoError(t, checkFrozenRecipes(f.work, frozen.Baseline.Recorded, frozen.Recipes))
	for _, name := range []string{"base", "two", "eight"} {
		for _, mode := range []string{"baseline", "trial"} {
			t.Run(name+" "+mode, func(t *testing.T) {
				recipes := maps.Clone(frozen.Recipes)
				pool := recipes[name]
				changed := &pool.Baseline
				if mode == "trial" {
					changed = &pool.Trial
				}
				changed.Steps = maps.Clone(changed.Steps)
				changed.Steps["parse"] = bytes.Replace(changed.Steps["parse"], []byte(`"version":8`), []byte(`"version":7`), 1)
				require.NotEqual(t, frozen.Recipes[name], pool)
				recipes[name] = pool
				err := checkFrozenRecipes(f.work, frozen.Baseline.Recorded, recipes)
				require.Equal(t, CodeFreeze, Code(err), "%v", errors.Unwrap(err))
				require.EqualError(t, errors.Unwrap(err), noTextBlocks)
			})
		}
	}
}

func TestProofFreeze_KeepsAnActiveReleaseOfEitherSchema(t *testing.T) {
	for name, old := range map[string][]string{"schema 2": {activeRel}, "schema 3": {}} {
		t.Run(name, func(t *testing.T) {
			f := newFreezeFixtureOf(t, "", old)
			_, err := Freeze(t.Context(), f.env, f.pools)
			require.NoError(t, err, "%v", errors.Unwrap(err))
		})
	}
}

func TestCheckTextBlocks_NeedsTheWholeRow(t *testing.T) {
	row := func(schema, snapshot, parse, record string) map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"build":    json.RawMessage(`{"version":2,"parameters":{"schema_version":` + schema + `}}`),
			"snapshot": json.RawMessage(`{"version":` + snapshot + `,"parameters":{}}`),
			"parse":    json.RawMessage(`{"version":` + parse + `,"parameters":{"schema":` + record + `}}`),
		}
	}
	require.NoError(t, checkTextBlocks(row("3", "4", "8", `"controls/2"`)))
	for name, steps := range map[string]map[string]json.RawMessage{
		"recipe 7 row":  row("2", "4", "7", `"controls/1"`),
		"recipe 6 row":  row("2", "3", "6", `"controls/1"`),
		"recipe 5 row":  row("2", "2", "5", `"controls/1"`),
		"schema":        row("2", "4", "8", `"controls/2"`),
		"snapshot":      row("3", "3", "8", `"controls/2"`),
		"parse":         row("3", "4", "7", `"controls/2"`),
		"record":        row("3", "4", "8", `"controls/1"`),
		"two versions":  row("3", "4", `8,"version":"8"`, `"controls/2"`),
		"text schema":   row(`"3"`, "4", "8", `"controls/2"`),
		"no recipes":    {},
		"broken recipe": {"build": json.RawMessage(`{`)},
	} {
		t.Run(name, func(t *testing.T) {
			err := checkTextBlocks(steps)
			require.Equal(t, CodeFreeze, Code(err))
			require.EqualError(t, errors.Unwrap(err), noTextBlocks)
		})
	}
}
