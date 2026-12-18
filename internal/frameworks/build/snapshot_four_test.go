package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func NonOCRSnapshotFourAcceptanceForTest(t *testing.T, capture OCRCapture) {
	t.Helper()
	work := fixture(t)
	var out bytes.Buffer
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: capture, projectDownstream: syntheticDownstreamProjector, inspectRestored: syntheticRestoredInspector}
	require.NoError(t, testRunWithOptions(context.Background(), "20990101", &out, fakeEmbedder{}, fakeDatabase{}, opts))
	require.Contains(t, out.String(), "snapshot complete")
	require.Contains(t, out.String(), "parse complete")
	require.Contains(t, out.String(), "evaluate complete")
	base := filepath.Join(work, "20990101")
	snap := snapshotManifestMap(t, base)
	require.EqualValues(t, 4, snap["recipe"].(map[string]any)["version"])
	require.EqualValues(t, 2, snap["recipe"].(map[string]any)["parameters"].(map[string]any)["ocr_selection"])
	lawReleases, present := snap["law_releases"]
	require.True(t, present)
	require.Equal(t, []any{}, lawReleases)
	inputs := snap["inputs"].(map[string]any)
	outputs := snap["outputs"].(map[string]any)
	for _, key := range []string{
		"trachuan/ocr-approvals.yaml",
		"trachuan/mapping-edges.jsonl",
		"trachuan/previous-identity.jsonl",
		"previous/manifest.json",
		"previous/manifest.sigstore.json",
	} {
		value, bound := inputs[key]
		require.True(t, bound, key)
		require.Nil(t, value, key)
		require.NotContains(t, outputs, key)
	}
	selectionBytes, err := os.ReadFile(filepath.Join(base, "snapshot", "ocr", "selection.jsonl"))
	require.NoError(t, err)
	require.Empty(t, selectionBytes)
	require.Equal(t, digest(nil), outputs["ocr/selection.jsonl"])
	rawParse, err := os.ReadFile(filepath.Join(base, "parse", "manifest.json"))
	require.NoError(t, err)
	var parseManifest map[string]any
	require.NoError(t, json.Unmarshal(rawParse, &parseManifest))
	require.EqualValues(t, 7, parseManifest["recipe"].(map[string]any)["version"])
	require.EqualValues(t, 2, parseManifest["recipe"].(map[string]any)["parameters"].(map[string]any)["ocr_gate"])
	catalogs := readRows[catalog](t, filepath.Join(base, "parse", "catalogs.jsonl"))
	require.Len(t, catalogs, 2)
	for _, c := range catalogs {
		require.Equal(t, "structured", c.TextSource)
	}
	out.Reset()
	require.NoError(t, testRunWithOptions(context.Background(), "20990101", &out, fakeEmbedder{}, fakeDatabase{}, opts))
	require.Equal(t, 7, strings.Count(out.String(), "skipped"))
}

func TestSnapshotFour_NonOCRRunCapturesAndReplays(t *testing.T) {
	NonOCRSnapshotFourAcceptanceForTest(t, &fakeCapture{})
}

func TestSnapshotFour_MappingEdgesFreezeAndAbsentPredecessors(t *testing.T) {
	t.Run("present edge file frozen and bound", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		edgeBytes := []byte("unparsed synthetic edge input\n")
		require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "mapping-edges.jsonl"), edgeBytes, 0600))
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		request := DatabaseRequest{RunID: "invented", WorkDir: work}
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
		m := snapshotManifestMap(t, base)
		inputs := m["inputs"].(map[string]any)
		outputs := m["outputs"].(map[string]any)
		require.Equal(t, digest(edgeBytes), inputs["trachuan/mapping-edges.jsonl"])
		require.Equal(t, digest(edgeBytes), outputs["trachuan/mapping-edges.jsonl"])
		frozenEdges, err := os.ReadFile(filepath.Join(base, "snapshot", "trachuan", "mapping-edges.jsonl"))
		require.NoError(t, err)
		require.Equal(t, edgeBytes, frozenEdges)
		for _, prev := range []string{"trachuan/previous-identity.jsonl", "previous/manifest.json", "previous/manifest.sigstore.json"} {
			value, bound := inputs[prev]
			require.True(t, bound, prev)
			require.Nil(t, value, prev)
			require.NotContains(t, outputs, prev)
			require.NoFileExists(t, filepath.Join(base, "snapshot", filepath.FromSlash(prev)))
		}
		require.NoError(t, os.Remove(filepath.Join(source, "trachuan", "mapping-edges.jsonl")))
		var out bytes.Buffer
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &out, nil, nil, opts))
		require.Contains(t, out.String(), "snapshot skipped")
		require.NoError(t, testRunStep(context.Background(), base, "parse", request, source, &bytes.Buffer{}, nil, nil, opts))
	})

	t.Run("size bound enforced on capture and resume", func(t *testing.T) {
		for _, size := range []int{16 * 1024 * 1024, 16*1024*1024 + 1} {
			t.Run(fmt.Sprint(size), func(t *testing.T) {
				work := fixture(t)
				source, _, err := prepare()
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "mapping-edges.jsonl"), bytes.Repeat([]byte(" "), size), 0600))
				base := filepath.Join(work, "20990101")
				require.NoError(t, os.MkdirAll(base, 0700))
				base, err = checkedDir(base)
				require.NoError(t, err)
				request := DatabaseRequest{RunID: "invented", WorkDir: work}
				opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
				err = testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
				if size > 16*1024*1024 {
					require.Error(t, err)
					require.NoDirExists(t, filepath.Join(base, "snapshot"))
					return
				}
				require.NoError(t, err)
				oversized := bytes.Repeat([]byte(" "), 16*1024*1024+1)
				require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "trachuan", "mapping-edges.jsonl"), oversized, 0600))
				m := snapshotManifestMap(t, base)
				m["inputs"].(map[string]any)["trachuan/mapping-edges.jsonl"] = digest(oversized)
				m["outputs"].(map[string]any)["trachuan/mapping-edges.jsonl"] = digest(oversized)
				raw, err := json.Marshal(m)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "manifest.json"), raw, 0600))
				for _, step := range []string{"snapshot", "parse"} {
					require.ErrorContains(t, testRunStep(context.Background(), base, step, request, source, &bytes.Buffer{}, nil, nil, opts), "exceeds size limit", step)
				}
			})
		}
	})

	t.Run("private input symlinks FIFO and directory refused", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			setup func(t *testing.T, source string)
		}{
			{"in-tree edge symlink", func(t *testing.T, source string) {
				target := filepath.Join(source, "trachuan", "real-edges.jsonl")
				require.NoError(t, os.WriteFile(target, []byte("synthetic\n"), 0600))
				require.NoError(t, os.Symlink(target, filepath.Join(source, "trachuan", "mapping-edges.jsonl")))
			}},
			{"outside edge symlink", func(t *testing.T, source string) {
				outside := filepath.Join(t.TempDir(), "outside.jsonl")
				require.NoError(t, os.WriteFile(outside, []byte("synthetic\n"), 0600))
				require.NoError(t, os.Symlink(outside, filepath.Join(source, "trachuan", "mapping-edges.jsonl")))
			}},
			{"symlinked trachuan directory", func(t *testing.T, source string) {
				sibling := filepath.Join(source, "sibling-trachuan")
				require.NoError(t, os.Rename(filepath.Join(source, "trachuan"), sibling))
				require.NoError(t, os.WriteFile(filepath.Join(sibling, "mapping-edges.jsonl"), []byte("synthetic\n"), 0600))
				require.NoError(t, os.Symlink(sibling, filepath.Join(source, "trachuan")))
			}},
			{"in-tree waiver symlink", func(t *testing.T, source string) {
				target := filepath.Join(source, "trachuan", "real-waivers.yaml")
				require.NoError(t, os.WriteFile(target, []byte("schema_version: 1\nwaivers: []\n"), 0600))
				require.NoError(t, os.Symlink(target, filepath.Join(source, "trachuan", "ocr-waivers.yaml")))
			}},
			{"FIFO at mapping edges", func(t *testing.T, source string) {
				require.NoError(t, unix.Mkfifo(filepath.Join(source, "trachuan", "mapping-edges.jsonl"), 0600))
			}},
			{"directory at mapping edges", func(t *testing.T, source string) {
				require.NoError(t, os.Mkdir(filepath.Join(source, "trachuan", "mapping-edges.jsonl"), 0700))
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				work := fixture(t)
				source, _, err := prepare()
				require.NoError(t, err)
				tc.setup(t, source)
				base := filepath.Join(work, "20990101")
				require.NoError(t, os.MkdirAll(base, 0700))
				base, err = checkedDir(base)
				require.NoError(t, err)
				err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}})
				require.Error(t, err)
				require.NoDirExists(t, filepath.Join(base, "snapshot"))
			})
		}

		t.Run("regular file under symlinked source root accepted", func(t *testing.T) {
			work := fixture(t)
			realSource := os.Getenv("FRAMEWORKS_SOURCE_DIR")
			edgeBytes := []byte("regular edge\n")
			require.NoError(t, os.WriteFile(filepath.Join(realSource, "trachuan", "mapping-edges.jsonl"), edgeBytes, 0600))
			alias := filepath.Join(filepath.Dir(realSource), "source-alias")
			require.NoError(t, os.Symlink(realSource, alias))
			t.Setenv("FRAMEWORKS_SOURCE_DIR", alias)
			source, _, err := prepare()
			require.NoError(t, err)
			base := filepath.Join(work, "20990101")
			require.NoError(t, os.MkdirAll(base, 0700))
			base, err = checkedDir(base)
			require.NoError(t, err)
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}))
			m := snapshotManifestMap(t, base)
			require.Equal(t, digest(edgeBytes), m["inputs"].(map[string]any)["trachuan/mapping-edges.jsonl"])
			require.Equal(t, digest(edgeBytes), m["outputs"].(map[string]any)["trachuan/mapping-edges.jsonl"])
		})
	})
}

func TestSnapshotFour_RefusesMissingKeysAndInvalidLawReleases(t *testing.T) {
	requiredKeys := []string{
		"trachuan/ocr-approvals.yaml",
		"trachuan/mapping-edges.jsonl",
		"trachuan/previous-identity.jsonl",
		"previous/manifest.json",
		"previous/manifest.sigstore.json",
	}
	for _, key := range requiredKeys {
		t.Run("missing input "+key, func(t *testing.T) {
			work := fixture(t)
			source, _, err := prepare()
			require.NoError(t, err)
			base := filepath.Join(work, "20990101")
			require.NoError(t, os.MkdirAll(base, 0700))
			base, err = checkedDir(base)
			require.NoError(t, err)
			request := DatabaseRequest{RunID: "invented", WorkDir: work}
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			m := snapshotManifestMap(t, base)
			delete(m["inputs"].(map[string]any), key)
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "manifest.json"), raw, 0600))
			for _, step := range []string{"snapshot", "parse"} {
				require.Error(t, testRunStep(context.Background(), base, step, request, source, &bytes.Buffer{}, nil, nil, opts), step)
			}
		})
	}

	validEntry := func(country string) map[string]any {
		return map[string]any{
			"country":         country,
			"rel":             "20990101",
			"sequence":        1,
			"manifest_sha256": strings.Repeat("a", 64),
			"dump_sha256":     strings.Repeat("b", 64),
			"dump_size":       1024,
			"schema_version":  9,
		}
	}

	addLawKeys := func(m map[string]any, country, manifestSHA string) {
		for i, key := range lawFrozenInputs(country) {
			h := strings.Repeat(string(rune('1'+i)), 64)
			if key == lawManifestInput(country) {
				h = manifestSHA
			}
			m["inputs"].(map[string]any)[key] = h
			m["outputs"].(map[string]any)[key] = h
		}
	}

	cases := []struct {
		name   string
		mutate func(map[string]any)
		valid  bool
	}{
		{"missing law_releases", func(m map[string]any) { delete(m, "law_releases") }, false},
		{"null law_releases", func(m map[string]any) { m["law_releases"] = nil }, false},
		{"object law_releases", func(m map[string]any) { m["law_releases"] = map[string]any{} }, false},
		{"extra top-level field", func(m map[string]any) { m["extra"] = 1 }, false},
		{"valid single law release", func(m map[string]any) {
			e := validEntry("vn")
			m["law_releases"] = []any{e}
			addLawKeys(m, "vn", e["manifest_sha256"].(string))
		}, true},
		{"valid sorted law releases", func(m map[string]any) {
			la, vn := validEntry("la"), validEntry("vn")
			m["law_releases"] = []any{la, vn}
			addLawKeys(m, "la", la["manifest_sha256"].(string))
			addLawKeys(m, "vn", vn["manifest_sha256"].(string))
		}, true},
		{"unsorted law releases", func(m map[string]any) { m["law_releases"] = []any{validEntry("vn"), validEntry("la")} }, false},
		{"duplicate country", func(m map[string]any) { m["law_releases"] = []any{validEntry("vn"), validEntry("vn")} }, false},
		{"extra field in entry", func(m map[string]any) {
			e := validEntry("vn")
			e["extra"] = "bad"
			m["law_releases"] = []any{e}
		}, false},
		{"missing country", func(m map[string]any) {
			e := validEntry("vn")
			delete(e, "country")
			m["law_releases"] = []any{e}
		}, false},
		{"missing rel", func(m map[string]any) {
			e := validEntry("vn")
			delete(e, "rel")
			m["law_releases"] = []any{e}
		}, false},
		{"missing sequence", func(m map[string]any) {
			e := validEntry("vn")
			delete(e, "sequence")
			m["law_releases"] = []any{e}
		}, false},
		{"missing manifest_sha256", func(m map[string]any) {
			e := validEntry("vn")
			delete(e, "manifest_sha256")
			m["law_releases"] = []any{e}
		}, false},
		{"missing dump_sha256", func(m map[string]any) {
			e := validEntry("vn")
			delete(e, "dump_sha256")
			m["law_releases"] = []any{e}
		}, false},
		{"missing dump_size", func(m map[string]any) {
			e := validEntry("vn")
			delete(e, "dump_size")
			m["law_releases"] = []any{e}
		}, false},
		{"missing schema_version", func(m map[string]any) {
			e := validEntry("vn")
			delete(e, "schema_version")
			m["law_releases"] = []any{e}
		}, false},
		{"zero sequence", func(m map[string]any) {
			e := validEntry("vn")
			e["sequence"] = 0
			m["law_releases"] = []any{e}
		}, false},
		{"zero dump_size", func(m map[string]any) {
			e := validEntry("vn")
			e["dump_size"] = 0
			m["law_releases"] = []any{e}
		}, false},
		{"float dump_size", func(m map[string]any) {
			e := validEntry("vn")
			e["dump_size"] = 1.5
			m["law_releases"] = []any{e}
		}, false},
		{"zero schema_version", func(m map[string]any) {
			e := validEntry("vn")
			e["schema_version"] = 0
			m["law_releases"] = []any{e}
		}, false},
		{"string schema_version", func(m map[string]any) {
			e := validEntry("vn")
			e["schema_version"] = "9"
			m["law_releases"] = []any{e}
		}, false},
		{"bad manifest_sha256", func(m map[string]any) {
			e := validEntry("vn")
			e["manifest_sha256"] = "not-hex"
			m["law_releases"] = []any{e}
		}, false},
		{"bad dump_sha256", func(m map[string]any) {
			e := validEntry("vn")
			e["dump_sha256"] = strings.Repeat("A", 64)
			m["law_releases"] = []any{e}
		}, false},
		{"bad country", func(m map[string]any) {
			e := validEntry("vn")
			e["country"] = "VN"
			m["law_releases"] = []any{e}
		}, false},
		{"bad rel", func(m map[string]any) {
			e := validEntry("vn")
			e["rel"] = "20991399"
			m["law_releases"] = []any{e}
		}, false},
		{"valid rel suffix", func(m map[string]any) {
			e := validEntry("vn")
			e["rel"] = "20990101_12"
			m["law_releases"] = []any{e}
			addLawKeys(m, "vn", e["manifest_sha256"].(string))
		}, true},
		{"invalid rel suffix zero", func(m map[string]any) {
			e := validEntry("vn")
			e["rel"] = "20990101_0"
			m["law_releases"] = []any{e}
		}, false},
		{"invalid rel suffix empty", func(m map[string]any) {
			e := validEntry("vn")
			e["rel"] = "20990101_"
			m["law_releases"] = []any{e}
		}, false},
		{"all four predecessor keys present", func(m map[string]any) {
			for i, key := range []string{"trachuan/previous-report.json", "trachuan/previous-identity.jsonl", "previous/manifest.json", "previous/manifest.sigstore.json"} {
				h := strings.Repeat(string(rune('a'+i)), 64)
				m["inputs"].(map[string]any)[key] = h
				m["outputs"].(map[string]any)[key] = h
			}
		}, true},
		{"present previous report alone", func(m map[string]any) {
			h := strings.Repeat("b", 64)
			m["inputs"].(map[string]any)["trachuan/previous-report.json"] = h
			m["outputs"].(map[string]any)["trachuan/previous-report.json"] = h
		}, false},
		{"present previous identity alone", func(m map[string]any) {
			h := strings.Repeat("c", 64)
			m["inputs"].(map[string]any)["trachuan/previous-identity.jsonl"] = h
			m["outputs"].(map[string]any)["trachuan/previous-identity.jsonl"] = h
		}, false},
		{"present previous manifest alone", func(m map[string]any) {
			h := strings.Repeat("d", 64)
			m["inputs"].(map[string]any)["previous/manifest.json"] = h
			m["outputs"].(map[string]any)["previous/manifest.json"] = h
		}, false},
		{"present previous sigstore alone", func(m map[string]any) {
			h := strings.Repeat("e", 64)
			m["inputs"].(map[string]any)["previous/manifest.sigstore.json"] = h
			m["outputs"].(map[string]any)["previous/manifest.sigstore.json"] = h
		}, false},
		{"non-hex output", func(m map[string]any) {
			m["outputs"].(map[string]any)["gaps.jsonl"] = "not-hex"
		}, false},
		{"input digest differs from output", func(m map[string]any) {
			m["inputs"].(map[string]any)["sources/frameworks.yaml"] = strings.Repeat("f", 64)
		}, false},
		{"input digest without output", func(m map[string]any) {
			m["inputs"].(map[string]any)["trachuan/mapping-edges.jsonl"] = strings.Repeat("a", 64)
		}, false},
		{"other input digest without output", func(m map[string]any) {
			m["inputs"].(map[string]any)["trachuan/floors.yaml"] = strings.Repeat("a", 64)
		}, false},
		{"missing fixed key", func(m map[string]any) {
			delete(m["inputs"].(map[string]any), "trachuan/titles.csv")
		}, false},
		{"null input with output", func(m map[string]any) {
			m["outputs"].(map[string]any)["trachuan/mapping-edges.jsonl"] = strings.Repeat("a", 64)
		}, false},
	}

	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	request := DatabaseRequest{RunID: "invented", WorkDir: work}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	baseline, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
	require.NoError(t, err)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var m map[string]any
			require.NoError(t, json.Unmarshal(baseline, &m))
			tc.mutate(m)
			raw, marshalErr := json.Marshal(m)
			require.NoError(t, marshalErr)
			_, readErr := readSnapshotWithManifest(base, parse.Default(), raw)
			if tc.valid {
				require.NoError(t, readErr)
			} else {
				require.Error(t, readErr)
			}
		})
	}

	t.Run("resume and replay refuse law release without keys or frozen files", func(t *testing.T) {
		var m map[string]any
		require.NoError(t, json.Unmarshal(baseline, &m))
		e := validEntry("vn")
		m["law_releases"] = []any{e}
		raw, marshalErr := json.Marshal(m)
		require.NoError(t, marshalErr)
		_, readErr := readSnapshotWithManifest(base, parse.Default(), raw)
		require.Error(t, readErr)

		addLawKeys(m, "vn", e["manifest_sha256"].(string))
		raw, marshalErr = json.Marshal(m)
		require.NoError(t, marshalErr)
		_, readErr = readSnapshotWithManifest(base, parse.Default(), raw)
		require.NoError(t, readErr)
		require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "manifest.json"), raw, 0600))
		for _, step := range []string{"snapshot", "parse"} {
			require.Error(t, testRunStep(context.Background(), base, step, request, source, &bytes.Buffer{}, nil, nil, opts), step)
		}
	})
}

func TestLegacySnapshots_ForbidNewKeysAndLawReleases(t *testing.T) {
	newKeys := []string{
		"trachuan/mapping-edges.jsonl",
		"trachuan/previous-identity.jsonl",
		"previous/manifest.json",
		"previous/manifest.sigstore.json",
	}
	for _, pair := range []recipePair{{2, 5}, {3, 6}} {
		t.Run(fmt.Sprintf("%d-%d", pair.snapshot, pair.parse), func(t *testing.T) {
			work := fixture(t)
			source, _, err := prepare()
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "mapping-edges.jsonl"), []byte("ignored in legacy\n"), 0600))
			base := filepath.Join(work, "20990101")
			require.NoError(t, os.MkdirAll(base, 0700))
			base, err = checkedDir(base)
			require.NoError(t, err)
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, recipePair: pair}
			request := DatabaseRequest{RunID: "invented", WorkDir: work}
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			baseline, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
			require.NoError(t, err)
			var orig map[string]any
			require.NoError(t, json.Unmarshal(baseline, &orig))
			require.NotContains(t, orig, "law_releases")
			for _, key := range newKeys {
				require.NotContains(t, orig["inputs"].(map[string]any), key)
				require.NotContains(t, orig["outputs"].(map[string]any), key)
			}
			require.NoFileExists(t, filepath.Join(base, "snapshot", "trachuan", "mapping-edges.jsonl"))
			for _, key := range newKeys {
				var m map[string]any
				require.NoError(t, json.Unmarshal(baseline, &m))
				m["inputs"].(map[string]any)[key] = nil
				raw, marshalErr := json.Marshal(m)
				require.NoError(t, marshalErr)
				_, readErr := readSnapshotWithManifest(base, parse.Default(), raw)
				require.Error(t, readErr, key)

				var withOut map[string]any
				require.NoError(t, json.Unmarshal(baseline, &withOut))
				withOut["outputs"].(map[string]any)[key] = strings.Repeat("a", 64)
				raw, marshalErr = json.Marshal(withOut)
				require.NoError(t, marshalErr)
				_, readErr = readSnapshotWithManifest(base, parse.Default(), raw)
				require.Error(t, readErr, key)
			}
			var withLaw map[string]any
			require.NoError(t, json.Unmarshal(baseline, &withLaw))
			withLaw["law_releases"] = []any{}
			raw, err := json.Marshal(withLaw)
			require.NoError(t, err)
			_, err = readSnapshotWithManifest(base, parse.Default(), raw)
			require.Error(t, err)
		})
	}
}
