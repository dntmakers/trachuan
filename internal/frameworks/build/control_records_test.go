package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"

	"github.com/stretchr/testify/require"
)

const invalidControlRecord = "invalid control record"

func markedControls() []Control {
	marked := Control{Code: "fw-alpha", Version: "v1", Citation: "A-1", CitationNorm: "A-1", Kind: "recommendation", Status: "active", TitleOriginal: "Invented", Body: "Audit:\nLook.", Notes: []string{}, Tables: []string{}}
	marked.BodyBlocks = []parse.TextBlock{{Format: "label", First: 0, Last: 0}, {Format: "text", First: 1, Last: 1}}
	empty, unknown := marked, marked
	empty.Citation, empty.Body, empty.BodyBlocks = "A-2", "", []parse.TextBlock{}
	unknown.Citation, unknown.BodyBlocks = "A-3", nil
	return []Control{marked, empty, unknown}
}

func encodedControls(t *testing.T, version int, controls []Control) []byte {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, writeControls(dir, version, controls, newStagedOutputs(dir)))
	data, err := os.ReadFile(filepath.Join(dir, "controls.jsonl"))
	require.NoError(t, err)
	return data
}

func TestControlRecords_OnlyRecipeEightCarriesBodyBlocks(t *testing.T) {
	controls := markedControls()
	dir := t.TempDir()
	require.NoError(t, writeRows(dir, "old.jsonl", controls))
	old, err := os.ReadFile(filepath.Join(dir, "old.jsonl"))
	require.NoError(t, err)
	require.NotContains(t, strings.ToLower(string(old)), "blocks")
	plain := markedControls()
	for i := range plain {
		plain[i].BodyBlocks = nil
	}
	for _, version := range []int{5, 6, 7} {
		require.Equal(t, old, encodedControls(t, version, controls))
		got, decodeErr := decodeControls(version, old)
		require.NoError(t, decodeErr)
		require.Equal(t, plain, got)
	}
	marked := encodedControls(t, 8, controls)
	got, err := decodeControls(8, marked)
	require.NoError(t, err)
	require.Equal(t, controls, got)
	lines := bytes.Split(bytes.TrimSpace(marked), []byte("\n"))
	for i, line := range bytes.Split(bytes.TrimSpace(old), []byte("\n")) {
		want := []string{`[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":1}]`, `[]`, `null`}[i]
		require.Equal(t, strings.TrimSuffix(string(line), "}")+`,"body_blocks":`+want+"}", string(lines[i]))
	}
}

func TestControlRecords_RefuseTheOtherShape(t *testing.T) {
	controls := markedControls()
	old, marked := string(encodedControls(t, 7, controls)), string(encodedControls(t, 8, controls))
	for _, version := range []int{5, 6, 7} {
		for name, raw := range map[string]string{
			"blocks":        marked,
			"null blocks":   strings.Replace(old, `"code"`, `"body_blocks":null,"code"`, 1),
			"folded blocks": strings.Replace(old, `"code"`, `"Body_Blocks":[],"code"`, 1),
		} {
			_, err := decodeControls(version, []byte(raw))
			require.EqualError(t, err, invalidControlRecord, "%d %s", version, name)
		}
	}
	for name, raw := range map[string]string{
		"recipe 7 rows":   old,
		"one row without": strings.Replace(marked, `,"body_blocks":null`, "", 1),
		"extra field":     strings.Replace(marked, `"code"`, `"extra":1,"code"`, 1),
		"folded field":    strings.Replace(marked, `"body_blocks"`, `"Body_blocks"`, 1),
		"repeated field":  strings.Replace(marked, `"code"`, `"body_blocks":null,"code"`, 1),
		"missing notes":   strings.Replace(marked, `"notes":[],`, "", 1),
		"object blocks":   strings.Replace(marked, `"body_blocks":[]`, `"body_blocks":{}`, 1),
		"extra key":       strings.Replace(marked, `"first":0`, `"kind":"x","first":0`, 1),
		"unknown format":  strings.Replace(marked, `"format":"label"`, `"format":"code"`, 1),
		"changed body":    strings.Replace(marked, `Look.`, `Look.\nTwice.`, 1),
		"cut row":         marked[:len(marked)-3],
	} {
		require.NotEqual(t, marked, raw, name)
		_, err := decodeControls(8, []byte(raw))
		require.EqualError(t, err, invalidControlRecord, name)
	}
	for _, version := range []int{0, 4, 9} {
		_, err := decodeControls(version, []byte(old))
		require.Error(t, err)
		require.Error(t, writeControls(t.TempDir(), version, controls, nil))
	}
}

func blockTable(blocks func(string) []parse.TextBlock) parse.Table {
	table := parse.Default()
	entry := table["nist-oscal-800-53"]
	entry.Catalog = func(data []byte, code, version string, expected *int) (*parse.Result, error) {
		result, err := parse.Default().ParseCatalog("nist-oscal-800-53", data, code, version, expected)
		if err == nil && code == "fw-alpha" {
			for i := range result.Nodes {
				result.Nodes[i].BodyBlocks = blocks(result.Nodes[i].Body)
			}
		}
		return result, err
	}
	table["nist-oscal-800-53"] = entry
	return table
}

func textBlocks(body string) []parse.TextBlock {
	if body == "" {
		return []parse.TextBlock{}
	}
	return []parse.TextBlock{{Format: "text", First: 0, Last: strings.Count(body, "\n")}}
}

func runBlocks(t *testing.T, rel string, table parse.Table, pair recipePair) (string, string, error) {
	t.Helper()
	var out bytes.Buffer
	options := RunOptions{ParserTable: table, OCRCapture: &fakeCapture{}, recipePair: pair, projectDownstream: syntheticDownstreamProjector, inspectRestored: syntheticRestoredInspector}
	err := testRunWithOptions(context.Background(), rel, &out, fakeEmbedder{}, fakeDatabase{}, options)
	return filepath.Join(os.Getenv("FRAMEWORKS_WORK_DIR"), rel), out.String(), err
}

func buildSchemaOf(t *testing.T, base string) (recipe, int) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(base, "build", "manifest.json"))
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal(raw, &m))
	return m.Recipe, int(m.Recipe.Parameters["schema_version"].(float64))
}

func TestRun_RecipeEightChangesOnlyBodyBlocks(t *testing.T) {
	fixture(t)
	table := blockTable(textBlocks)
	seven, _, err := runBlocks(t, "20990101", table, recipePair{4, 7})
	require.NoError(t, err)
	eight, log, err := runBlocks(t, "20990102", table, recipePair{})
	require.NoError(t, err)
	read := func(base, name string) []byte {
		data, readErr := os.ReadFile(filepath.Join(base, name))
		require.NoError(t, readErr)
		return data
	}
	for _, name := range []string{"parse/catalogs.jsonl", "parse/gaps.jsonl", "relate/edges.jsonl", "relate/gaps.jsonl", "chunk/chunks.jsonl", "chunk/gaps.jsonl", "build/cases.jsonl"} {
		require.Equal(t, read(seven, name), read(eight, name), name)
	}
	old, err := decodeControls(7, read(seven, "parse/controls.jsonl"))
	require.NoError(t, err)
	next, err := decodeControls(8, read(eight, "parse/controls.jsonl"))
	require.NoError(t, err)
	marked := 0
	for i := range next {
		if next[i].Code == "fw-alpha" {
			require.Equal(t, textBlocks(next[i].Body), next[i].BodyBlocks)
			marked++
		} else {
			require.Nil(t, next[i].BodyBlocks)
		}
		next[i].BodyBlocks = nil
	}
	require.Positive(t, marked)
	require.Equal(t, old, next)
	sevenBuild, schemaVersion := buildSchemaOf(t, seven)
	require.Equal(t, 2, schemaVersion)
	eightBuild, schemaVersion := buildSchemaOf(t, eight)
	require.Equal(t, 3, schemaVersion)
	require.True(t, sameRecipe(buildRecipe(), eightBuild))
	hash, err := schema.SchemaSHA256(3, embedding.DocumentRecipe1().Dimensions)
	require.NoError(t, err)
	require.Equal(t, hash, eightBuild.Parameters["schema_sha256"])
	eightBuild.Parameters["schema_version"], eightBuild.Parameters["schema_sha256"] = sevenBuild.Parameters["schema_version"], sevenBuild.Parameters["schema_sha256"]
	require.True(t, sameRecipe(sevenBuild, eightBuild))

	require.NotContains(t, strings.ToLower(log), "block")
	require.NoError(t, filepath.WalkDir(eight, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		has := bytes.Contains(data, []byte("body_blocks")) || bytes.Contains(data, []byte("BodyBlocks")) || bytes.Contains(data, []byte(`"format":"text"`))
		if name, relErr := filepath.Rel(eight, path); relErr != nil || has != (name == filepath.Join("parse", "controls.jsonl")) {
			return fmt.Errorf("body blocks: found=%t in %s", has, name)
		}
		return nil
	}))

	for base, pair := range map[string]recipePair{seven: {}, eight: {4, 7}} {
		before := read(base, "parse/manifest.json")
		_, _, err = runBlocks(t, filepath.Base(base), table, pair)
		require.NoError(t, err)
		require.Equal(t, before, read(base, "parse/manifest.json"))
	}
}

func TestRun_RefusesInvalidBodyBlocksWithoutNamingThem(t *testing.T) {
	fixture(t)
	bad := func(string) []parse.TextBlock { return []parse.TextBlock{{Format: "text", First: 0, Last: 7}} }
	base, log, err := runBlocks(t, "20990101", blockTable(bad), recipePair{})
	require.ErrorContains(t, err, invalidControlRecord)
	for _, text := range []string{err.Error(), log} {
		require.NotContains(t, strings.ToLower(text), "block")
		require.NotContains(t, text, "A-2")
		require.NotContains(t, text, "private")
	}
	require.NoFileExists(t, filepath.Join(base, "parse", "controls.jsonl"))
	_, _, err = runBlocks(t, "20990102", blockTable(bad), recipePair{4, 7})
	require.NoError(t, err)
}

func TestReaders_RefuseControlsOfTheOtherRecord(t *testing.T) {
	fixture(t)
	table := blockTable(textBlocks)
	seven, _, err := runBlocks(t, "20990101", table, recipePair{4, 7})
	require.NoError(t, err)
	eight, _, err := runBlocks(t, "20990102", table, recipePair{})
	require.NoError(t, err)
	for base, other := range map[string]string{seven: eight, eight: seven} {
		data, readErr := os.ReadFile(filepath.Join(other, "parse", "controls.jsonl"))
		require.NoError(t, readErr)
		path := filepath.Join(base, "parse", "manifest.json")
		raw, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		var m manifest
		require.NoError(t, json.Unmarshal(raw, &m))
		m.Outputs["controls.jsonl"] = digest(data)
		raw, readErr = json.Marshal(m)
		require.NoError(t, readErr)
		frozen := testStepSnapshot(t, base, table)
		state := frozen.artifactState()
		state.parserTable = table
		step, readErr := state.captureBytes(base, "parse", raw)
		require.NoError(t, readErr)
		step.data.files["controls.jsonl"], step.data.loaded["controls.jsonl"] = data, true
		_, readErr = readControls(frozen, base)
		require.EqualError(t, readErr, invalidControlRecord)
		_, readErr = readDatabaseInputs(base, frozen)
		require.EqualError(t, readErr, invalidControlRecord)
		require.EqualError(t, chunkStep(context.Background(), base, t.TempDir(), frozen), invalidControlRecord)
		_, readErr = loadFrozenLawInputs(frozen, base)
		require.EqualError(t, readErr, invalidControlRecord)
	}
}

func TestParseVersionFor(t *testing.T) {
	for _, tc := range []struct {
		pair     recipePair
		snapshot int
		want     int
	}{
		{recipePair{}, 2, 5}, {recipePair{}, 3, 6}, {recipePair{}, 4, 8},
		{recipePair{4, 7}, 4, 7}, {recipePair{4, 8}, 4, 8}, {recipePair{4, 8}, 3, 6}, {recipePair{4, 8}, 2, 5}, {recipePair{3, 6}, 4, 8}, {recipePair{4, 8}, 9, 0},
	} {
		require.Equal(t, tc.want, parseVersionFor(tc.pair, tc.snapshot))
	}
	require.Equal(t, recipePair{4, 8}, newRunRecipePair())
	require.Equal(t, 3, buildSchemaVersion)
	require.Equal(t, buildSchemaVersion, steprecipe.ReleaseSchema(newRunRecipePair().parse))
}

func TestRun_ResumesAnOldRunOnItsOwnParseRecipe(t *testing.T) {
	fixture(t)
	table := blockTable(textBlocks)
	base, _, err := runBlocks(t, "20990101", table, recipePair{4, 7})
	require.NoError(t, err)
	parsed, err := os.ReadFile(filepath.Join(base, "parse", "manifest.json"))
	require.NoError(t, err)
	resume := func(steps ...string) (map[string]any, int) {
		for _, step := range steps {
			require.NoError(t, os.RemoveAll(filepath.Join(base, step)))
		}
		_, _, resumeErr := runBlocks(t, "20990101", table, recipePair{})
		require.NoError(t, resumeErr)
		step := testStepSnapshot(t, base, table).artifactState()
		stored, resumeErr := step.capture(base, "parse")
		require.NoError(t, resumeErr)
		_, version := buildSchemaOf(t, base)
		require.Equal(t, steprecipe.ReleaseSchema(stored.manifest.Recipe.Version), version)
		return stored.manifest.Recipe.Parameters, version
	}
	params, version := resume("relate", "chunk", "embed", "build", "evaluate")
	require.Equal(t, "controls/1", params["schema"])
	require.Equal(t, 2, version)
	kept, err := os.ReadFile(filepath.Join(base, "parse", "manifest.json"))
	require.NoError(t, err)
	require.Equal(t, parsed, kept)
	params, version = resume("parse", "relate", "chunk", "embed", "build", "evaluate")
	require.Equal(t, "controls/2", params["schema"])
	require.Equal(t, 3, version)
}

func TestStepRecipe_ParseNamesTheRecordItWrites(t *testing.T) {
	r := stepRecipe("parse")
	require.Equal(t, 8, r.Version)
	require.Equal(t, "controls/2", r.Parameters["schema"])
}

func TestRun_RefusesABuildOfTheOtherSchema(t *testing.T) {
	fixture(t)
	table := blockTable(textBlocks)
	for rel, pair := range map[string]recipePair{"20990101": {4, 7}, "20990102": {}} {
		base, _, err := runBlocks(t, rel, table, pair)
		require.NoError(t, err)
		m, version := buildSchemaOf(t, base)
		frozen := testStepSnapshot(t, base, table)
		stored, err := storedBuildRecipe(base, frozen)
		require.NoError(t, err)
		require.True(t, sameRecipe(m, stored))
		path := filepath.Join(base, "build", "manifest.json")
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var changed map[string]any
		require.NoError(t, json.Unmarshal(raw, &changed))
		changed["recipe"] = withBuildSchema(m, 5-version)
		raw, err = json.Marshal(changed)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, raw, 0o600))
		_, err = storedBuildRecipe(base, testStepSnapshot(t, base, table))
		require.Error(t, err)
		require.NotContains(t, err.Error(), "block")
	}
}
