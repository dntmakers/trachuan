//go:build frameworksproof

package proof

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func recordOtherExtractor(t *testing.T, base string) {
	t.Helper()
	changed := func(raw []byte) []byte {
		out := regexp.MustCompile(`"pdf_extractor_version":"[^"]*"`).ReplaceAll(raw, []byte(`"pdf_extractor_version":"26.11.0"`))
		require.NotEqual(t, raw, out)
		return out
	}
	var replace []string
	for _, step := range []string{"parse", "relate", "chunk", "embed"} {
		path := filepath.Join(base, step, "manifest.json")
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		next := []byte(strings.NewReplacer(replace...).Replace(string(raw)))
		if step == "parse" {
			next = changed(raw)
		}
		writePrivate(t, path, next)
		replace = append(replace, sum(raw), sum(next))
	}
}

func TestProofFreeze_RefusesARecordedRunWithOtherRecipes(t *testing.T) {
	for name, rel := range map[string]string{"two": twoRel, "eight": eightRel} {
		t.Run(name, func(t *testing.T) {
			f := newFreezeFixture(t)
			f.changeParse = recordOtherExtractor
			f.buildOriginal(t, rel, poolCodes(name), false)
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
