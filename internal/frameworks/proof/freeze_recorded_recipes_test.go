//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func recordParseEight(t *testing.T, base string) {
	t.Helper()
	path := filepath.Join(base, "parse", "controls.jsonl")
	controls, err := os.ReadFile(path)
	require.NoError(t, err)
	marked := bytes.ReplaceAll(controls, []byte("}\n"), []byte(",\"body_blocks\":null}\n"))
	require.NotEqual(t, controls, marked)
	writePrivate(t, path, marked)
	replace := []string{sum(controls), sum(marked), `"version":7,`, `"version":8,`, "controls/1", "controls/2"}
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

func TestProofFreeze_RefusesARecordedRunWithOtherRecipes(t *testing.T) {
	for _, rel := range []string{twoRel, eightRel} {
		t.Run(rel, func(t *testing.T) {
			f := newFreezeFixture(t)
			codes := map[string]string{twoRel: "two", eightRel: "eight"}
			f.markedRel = rel
			f.buildOriginal(t, rel, poolCodes(codes[rel]), false)
			_, _, _, err := verifyRecordedRun(t.Context(), f.work, f.env, rel, map[string]Member{}, map[string]FrozenEvidence{})
			require.NoError(t, err, "%v", errors.Unwrap(err))
			_, err = Freeze(t.Context(), f.env, f.pools)
			require.Equal(t, CodeBinding, Code(err))
			require.ErrorContains(t, errors.Unwrap(err), "recorded recipes differ from the frozen pool")
		})
	}
}

func TestRecordedRecipes_MatchTheFrozenPool(t *testing.T) {
	recipes := func(change map[string]string) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		for _, step := range originalSteps {
			out[step] = json.RawMessage(`{"name":"` + step + `","version":7,"parameters":{"schema":"controls/1"}}`)
		}
		out["build"] = json.RawMessage(`{"name":"build","version":2,"parameters":{"schema_version":2,"lexical_runtime":{"go":"go1.27.0"}}}`)
		for step, raw := range change {
			out[step] = json.RawMessage(raw)
		}
		return out
	}
	frozen := recipes(nil)
	require.NoError(t, checkRecordedRecipes(recipes(nil), frozen))
	require.NoError(t, checkRecordedRecipes(recipes(map[string]string{
		"build": `{"parameters":{"lexical_runtime":{"go":"go1.26.0"},"schema_version":2},"version":2,"name":"build"}`,
	}), frozen))
	for name, change := range map[string]map[string]string{
		"parse version": {"parse": `{"name":"parse","version":8,"parameters":{"schema":"controls/1"}}`},
		"record schema": {"parse": `{"name":"parse","version":7,"parameters":{"schema":"controls/2"}}`},
		"build schema":  {"build": `{"name":"build","version":2,"parameters":{"schema_version":3,"lexical_runtime":{"go":"go1.27.0"}}}`},
		"no runtime":    {"build": `{"name":"build","version":2,"parameters":{"schema_version":2}}`},
		"parse runtime": {"parse": `{"name":"parse","version":7,"parameters":{"schema":"controls/1","lexical_runtime":{}}}`},
		"null recipe":   {"embed": `null`},
		"no recipe":     {"embed": ``},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, CodeBinding, Code(checkRecordedRecipes(recipes(change), frozen)))
		})
	}
	missing := recipes(nil)
	delete(missing, "evaluate")
	require.Equal(t, CodeBinding, Code(checkRecordedRecipes(missing, frozen)))
	require.Equal(t, CodeBinding, Code(checkRecordedRecipes(recipes(nil), missing)))
	require.Equal(t, CodeBinding, Code(checkRecordedRecipes(recipes(map[string]string{"later": `{}`}), frozen)))
}
