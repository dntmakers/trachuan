package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestRun_ChangedInputStops(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	dir := filepath.Join(work, "20990101/snapshot")
	path := filepath.Join(dir, "trachuan/titles.csv")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	data = append(data, []byte("fw-beta,v1,A,Another title\n")...)
	require.NoError(t, os.WriteFile(path, data, 0600))
	manifestPath := filepath.Join(dir, "manifest.json")
	encoded, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal(encoded, &m))
	hash := digest(data)
	m.Inputs["trachuan/titles.csv"] = &hash
	m.Outputs["trachuan/titles.csv"] = hash
	encoded, err = json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(manifestPath, append(encoded, '\n'), 0600))
	err = testRun(context.Background(), "20990101", &bytes.Buffer{})
	require.ErrorContains(t, err, "parse: inputs or recipe changed")
}

func TestRun_InvalidExistingStepStops(t *testing.T) {
	for _, scenario := range []string{"missing manifest", "recipe", "extra output", "symlink"} {
		t.Run(scenario, func(t *testing.T) {
			work := fixture(t)
			require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
			dir := filepath.Join(work, "20990101/chunk")
			switch scenario {
			case "missing manifest":
				require.NoError(t, os.Remove(filepath.Join(dir, "manifest.json")))
			case "recipe":
				path := filepath.Join(dir, "manifest.json")
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				data = bytes.Replace(data, []byte(`"limit":512`), []byte(`"limit":256`), 1)
				require.NoError(t, os.WriteFile(path, data, 0600))
			case "extra output":
				require.NoError(t, os.WriteFile(filepath.Join(dir, "extra"), []byte("unexpected"), 0600))
			case "symlink":
				path := filepath.Join(dir, "chunks.jsonl")
				require.NoError(t, os.Rename(path, path+".old"))
				require.NoError(t, os.Symlink(path+".old", path))
			}
			require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "chunk")
		})
	}
}

func TestRun_FailedStepLeavesTemporaryDirectory(t *testing.T) {
	work := fixture(t)
	path := filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan/titles.csv")
	require.NoError(t, os.WriteFile(path, []byte("code,version,citation,title\nfw-alpha,v1,A,private\nfw-alpha,v1,A,duplicate\n"), 0600))
	require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "parse")
	base := filepath.Join(work, "20990101")
	require.NoDirExists(t, filepath.Join(base, "parse"))
	matches, err := filepath.Glob(filepath.Join(base, ".tmp-parse-*"))
	require.NoError(t, err)
	require.Len(t, matches, 1)
	entries, err := os.ReadDir(matches[0])
	require.NoError(t, err)
	require.Empty(t, entries)
	require.DirExists(t, filepath.Join(base, "snapshot"))
}

func TestRun_OptionalInputs(t *testing.T) {
	work := fixture(t)
	source := os.Getenv("FRAMEWORKS_SOURCE_DIR")
	require.NoError(t, os.Remove(filepath.Join(source, "trachuan/titles.csv")))
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan/ocr-waivers.yaml"), []byte("waivers: []\n"), 0600))
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	data, err := os.ReadFile(filepath.Join(work, "20990101/snapshot/manifest.json"))
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal(data, &m))
	require.Contains(t, m.Inputs, "trachuan/titles.csv")
	require.Nil(t, m.Inputs["trachuan/titles.csv"])
	require.NotNil(t, m.Inputs["trachuan/ocr-waivers.yaml"])
	controls := readRows[Control](t, filepath.Join(work, "20990101/parse/controls.jsonl"))
	require.Nil(t, controls[1].Title)
	require.Equal(t, "publisher private title", *controls[4].Title)
}

func TestSnapshotInputs_RefusesSymlinkDirectory(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	dir := filepath.Join(work, "20990101/snapshot")
	require.NoError(t, os.Rename(filepath.Join(dir, "sources"), filepath.Join(work, "moved")))
	require.NoError(t, os.Symlink(filepath.Join(work, "moved"), filepath.Join(dir, "sources")))
	_, err := snapshotInputs(dir)
	require.Error(t, err)
}

func TestRun_OldParseRecipeRefused(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	path := filepath.Join(work, "20990101/parse/manifest.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal(data, &m))
	m.Recipe.Version = 1
	data, err = json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "parse: inputs or recipe changed")
}

func TestRunStepRejectsInvalidRecipePairs(t *testing.T) {
	for _, tc := range []struct {
		name            string
		snapshot, parse int
		mutate          func(map[string]any)
	}{
		{"mixed old snapshot", 2, 6, nil},
		{"mixed old parse", 3, 5, nil},
		{"extra field", 3, 6, func(p map[string]any) { p["extra"] = 1 }},
		{"wrong gate type", 3, 6, func(p map[string]any) { p["ocr_gate"] = true }},
		{"wrong pages type", 3, 6, func(p map[string]any) { p["parsers"].([]any)[0].(map[string]any)["ocr_pages"] = 1 }},
		{"extra runtime", 3, 6, func(p map[string]any) { p["pdf_runtime_sha256"] = strings.Repeat("a", 64) }},
		{"forged layout and runtime", 3, 6, func(p map[string]any) {
			p["parsers"].([]any)[0].(map[string]any)["layout"] = true
			p["pdf_runtime_sha256"] = strings.Repeat("a", 64)
		}},
		{"missing runtime", 3, 6, func(p map[string]any) {
			entry := parse.Default()["iso27002-2022-pdf"]
			binding := steprecipe.BindingFor("iso27002-2022-pdf", entry).Map()
			binding["ocr_pages"] = false
			p["parsers"] = []any{binding}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			require.NoError(t, RunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, RunOptions{recipePair: recipePair{2, 5}}))
			base := filepath.Join(work, "20990101")
			for _, step := range []string{"snapshot", "parse"} {
				path := filepath.Join(base, step, "manifest.json")
				raw, err := os.ReadFile(path)
				require.NoError(t, err)
				var m manifest
				require.NoError(t, json.Unmarshal(raw, &m))
				if step == "snapshot" && tc.snapshot == 3 {
					m.Recipe.Version = 3
					m.Recipe.Parameters["ocr_selection"] = 1
				}
				if step == "parse" && tc.parse == 6 {
					m.Recipe.Version = 6
					m.Recipe.Parameters["ocr_gate"], m.Recipe.Parameters["ocr_waivers"] = 1, 1
					for _, b := range m.Recipe.Parameters["parsers"].([]any) {
						b.(map[string]any)["ocr_pages"] = false
					}
					if tc.mutate != nil {
						tc.mutate(m.Recipe.Parameters)
					}
				}
				raw, err = json.Marshal(m)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(path, raw, 0600))
			}
			require.NoError(t, os.RemoveAll(filepath.Join(base, "relate")))
			base, err := checkedDir(base)
			require.NoError(t, err)
			err = runStep(context.Background(), base, "relate", DatabaseRequest{RunID: "invented"}, "", &bytes.Buffer{}, nil, nil, RunOptions{OCRCapture: &fakeCapture{}})
			require.ErrorContains(t, err, "recipe")
			require.NoDirExists(t, filepath.Join(base, "relate"))
		})
	}
}

func TestRunReplaysLegacyManifestsByteForByte(t *testing.T) {
	fixtureDir, err := filepath.Abs("testdata")
	require.NoError(t, err)
	work := fixture(t)
	require.NoError(t, RunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, RunOptions{recipePair: recipePair{2, 5}}))
	base := filepath.Join(work, "20990101")
	originals := map[string][]byte{}
	for _, step := range []string{"snapshot", "parse"} {
		legacy, err := os.ReadFile(filepath.Join(fixtureDir, "legacy-"+step+".json"))
		require.NoError(t, err)
		path := filepath.Join(base, step, "manifest.json")
		current, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, legacy, current)
		require.NoError(t, os.WriteFile(path, legacy, 0600))
		originals[step] = legacy
	}
	var out bytes.Buffer
	require.NoError(t, testRun(context.Background(), "20990101", &out))
	for _, step := range []string{"snapshot", "parse"} {
		require.Contains(t, out.String(), step+" skipped")
		got, err := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, err)
		require.Equal(t, originals[step], got)
	}
}

func TestRunStepReadsSealedVersionThreePair(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	snapshotPath := filepath.Join(base, "snapshot", "manifest.json")
	raw, err := os.ReadFile(snapshotPath)
	require.NoError(t, err)
	var snapshot manifest
	require.NoError(t, json.Unmarshal(raw, &snapshot))
	snapshot.Recipe.Version = 3
	snapshot.Recipe.Parameters["ocr_selection"] = 1
	raw, err = json.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(snapshotPath, raw, 0600))
	snapshotHash := digest(raw)
	parsePath := filepath.Join(base, "parse", "manifest.json")
	raw, err = os.ReadFile(parsePath)
	require.NoError(t, err)
	var parsed manifest
	require.NoError(t, json.Unmarshal(raw, &parsed))
	parsed.Recipe.Version = 6
	parsed.Recipe.Parameters["ocr_gate"], parsed.Recipe.Parameters["ocr_waivers"] = 1, 1
	for _, binding := range parsed.Recipe.Parameters["parsers"].([]any) {
		binding.(map[string]any)["ocr_pages"] = false
	}
	parsed.Inputs["snapshot/manifest.json"] = &snapshotHash
	raw, err = json.Marshal(parsed)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(parsePath, raw, 0600))
	base, err = checkedDir(base)
	require.NoError(t, err)
	for _, step := range []string{"snapshot", "parse"} {
		var out bytes.Buffer
		require.NoError(t, runStep(context.Background(), base, step, DatabaseRequest{RunID: "invented"}, "", &out, nil, nil, RunOptions{OCRCapture: &fakeCapture{}}))
		require.Contains(t, out.String(), step+" skipped")
	}
}

func TestRunStepWritesParseForVersionThreeSnapshot(t *testing.T) {
	work := fixture(t)
	runGoldenSnapshot(t)
	base := filepath.Join(work, "20990101")
	snapshotPath := filepath.Join(base, "snapshot", "manifest.json")
	raw, err := os.ReadFile(snapshotPath)
	require.NoError(t, err)
	var snapshot manifest
	require.NoError(t, json.Unmarshal(raw, &snapshot))
	snapshot.Recipe.Version = 3
	snapshot.Recipe.Parameters["ocr_selection"] = 1
	raw, err = json.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(snapshotPath, raw, 0600))
	base, err = checkedDir(base)
	require.NoError(t, err)
	parseDir := filepath.Join(base, "parse")
	require.NoDirExists(t, parseDir)
	capture := &fakeCapture{}
	err = runStep(context.Background(), base, "parse", DatabaseRequest{RunID: "invented"}, "", &bytes.Buffer{}, nil, nil, RunOptions{OCRCapture: capture})
	require.NoError(t, err)
	require.DirExists(t, parseDir)
	require.Equal(t, 1, capture.gateCalls)
}

func TestLegacySnapshotRebuildsParseFive(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	request := DatabaseRequest{RunID: "invented", WorkDir: work}
	require.NoError(t, runStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, RunOptions{recipePair: recipePair{2, 5}}))
	require.NoError(t, runStep(context.Background(), base, "parse", request, source, &bytes.Buffer{}, nil, nil, RunOptions{OCRCapture: &fakeCapture{}}))
	data, err := os.ReadFile(filepath.Join(base, "parse", "manifest.json"))
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal(data, &m))
	require.Equal(t, 5, m.Recipe.Version)
	require.NotContains(t, m.Recipe.Parameters, "ocr_gate")
}
