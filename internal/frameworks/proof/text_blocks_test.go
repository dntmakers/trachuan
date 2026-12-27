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
	recipes := func(change map[string]string) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		for _, step := range originalSteps {
			out[step] = json.RawMessage(`{"name":"` + step + `","version":1,"parameters":{}}`)
		}
		out["build"] = json.RawMessage(`{"name":"build","version":2,"parameters":{"schema_version":3,"schema_sha256":"invented"}}`)
		out["snapshot"] = json.RawMessage(`{"name":"snapshot","version":4,"parameters":{}}`)
		out["parse"] = json.RawMessage(`{"name":"parse","version":8,"parameters":{"schema":"controls/2","ocr_gate":2}}`)
		for step, raw := range change {
			out[step] = json.RawMessage(raw)
		}
		return out
	}
	build := func(parameters string) map[string]string {
		return map[string]string{"build": `{"name":"build","version":2,"parameters":` + parameters + `}`}
	}
	snapshot := func(fields string) map[string]string {
		return map[string]string{"snapshot": `{"name":"snapshot",` + fields + `}`}
	}
	parse := func(version, parameters string) map[string]string {
		return map[string]string{"parse": `{"name":"parse","version":` + version + `,"parameters":` + parameters + `}`}
	}
	const record = `{"schema":"controls/2"}`
	require.NoError(t, checkTextBlocks(recipes(nil)))
	require.NoError(t, checkTextBlocks(recipes(parse("8", record))))
	refused := map[string]map[string]string{
		"schema 2":                  build(`{"schema_version":2}`),
		"text schema":               build(`{"schema_version":"3"}`),
		"decimal schema":            build(`{"schema_version":3.0}`),
		"null schema":               build(`{"schema_version":null}`),
		"no schema":                 build(`{}`),
		"two schemas":               build(`{"schema_version":2,"schema_version":3}`),
		"equal schemas":             build(`{"schema_version":3,"schema_version":3}`),
		"schema in another case":    build(`{"Schema_Version":3}`),
		"schemas in two cases":      build(`{"Schema_Version":2,"schema_version":3}`),
		"null build parameters":     build(`null`),
		"snapshot 3":                snapshot(`"version":3,"parameters":{}`),
		"null snapshot":             snapshot(`"version":null,"parameters":{}`),
		"no snapshot version":       snapshot(`"parameters":{}`),
		"two snapshots":             snapshot(`"version":3,"version":4,"parameters":{}`),
		"equal snapshots":           snapshot(`"version":4,"version":4,"parameters":{}`),
		"snapshot in another case":  snapshot(`"Version":4,"parameters":{}`),
		"null snapshot parameters":  snapshot(`"version":4,"parameters":null`),
		"no snapshot parameters":    snapshot(`"version":4`),
		"extra snapshot field":      snapshot(`"version":4,"parameters":{},"extra":1`),
		"parse 7":                   parse("7", record),
		"null parse":                parse("null", record),
		"two parses":                parse(`7,"version":8`, record),
		"equal parses":              parse(`8,"version":8`, record),
		"two parse types":           parse(`8,"version":"8"`, record),
		"controls/1":                parse("8", `{"schema":"controls/1"}`),
		"null record":               parse("8", `{"schema":null}`),
		"no record":                 parse("8", `{}`),
		"two records":               parse("8", `{"schema":"controls/1","schema":"controls/2"}`),
		"equal records":             parse("8", `{"schema":"controls/2","schema":"controls/2"}`),
		"record in another case":    parse("8", `{"Schema":"controls/2"}`),
		"null parse parameters":     parse("8", `null`),
		"two parse parameters":      parse("8", `{"schema":"controls/1"},"parameters":`+record),
		"parse in another case":     {"parse": `{"Name":"parse","Version":8,"Parameters":{"Schema":"controls/2"}}`},
		"parse with another name":   {"parse": `{"name":"build","version":8,"parameters":` + record + `}`},
		"null parse name":           {"parse": `{"name":null,"version":8,"parameters":` + record + `}`},
		"parse with trailing data":  {"parse": `{"name":"parse","version":8,"parameters":` + record + `} {}`},
		"null parse recipe":         {"parse": `null`},
		"no parse recipe":           {"parse": ``},
		"broken parse recipe":       {"parse": `{`},
		"null embed recipe":         {"embed": `null`},
		"embed under another name":  {"embed": `{"name":"chunk","version":1,"parameters":{}}`},
		"two embed versions":        {"embed": `{"name":"embed","version":1,"version":1,"parameters":{}}`},
		"null embed version":        {"embed": `{"name":"embed","version":null,"parameters":{}}`},
		"a step outside the roster": {"later": `{"name":"later","version":1,"parameters":{}}`},
	}
	steps := map[string]map[string]json.RawMessage{"no recipes": {}}
	for name, change := range refused {
		steps[name] = recipes(change)
	}
	for _, step := range originalSteps {
		missing := recipes(nil)
		delete(missing, step)
		steps["no "+step] = missing
	}
	for name, changed := range steps {
		t.Run(name, func(t *testing.T) {
			err := checkTextBlocks(changed)
			require.Equal(t, CodeFreeze, Code(err))
			require.EqualError(t, errors.Unwrap(err), noTextBlocks)
		})
	}
}
