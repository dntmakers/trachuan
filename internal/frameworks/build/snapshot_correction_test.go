package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

const correctedOCRRegistry = "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 3\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      vision_terms: invented-vision\n      checkers:\n        - checker_recipe: agent-sol/framework-ocr-check-agent-1\n          checker_terms: coding-agents-2026-11-30\n      correction:\n        recipe: agent-sol/framework-ocr-correct-1\n        terms: coding-agents-2026-12-01\n        checkers:\n          - checker_recipe: agent-sol/framework-ocr-check-corrected-1\n            checker_terms: coding-agents-2026-12-01\n"

const legacyOCRRegistry = "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 1\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n"

func correctedOCRRun(t *testing.T, decision OCRGateDecision) (string, string, *fakeCapture, RunOptions, []byte) {
	t.Helper()
	return ocrRegistryRun(t, correctedOCRRegistry, decision)
}

func ocrRegistryRun(t *testing.T, block string, decision OCRGateDecision) (string, string, *fakeCapture, RunOptions, []byte) {
	t.Helper()
	work := fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	value := strings.Replace(string(pdfFixtureRegistry(data)), "iso27002-2022-pdf", "invented-pdf", 1)
	value = strings.Replace(value, "    parse_source: fw-alpha.json\n", block, 1)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(value), 0600))
	waiver := []byte("schema_version: 1\nwaivers: []\n")
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan", "ocr-waivers.yaml"), waiver, 0600))
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.Layout, entry.OCRPages = false, true
	original := entry.Parse
	entry.Parse = func(in parse.PDFInputs, sha string, expected *int) (*parse.Result, error) {
		require.Equal(t, decision.Pages, in.Layout)
		return original(parse.PDFInputs{Layout: []string{"invented"}}, sha, expected)
	}
	table["invented-pdf"] = entry
	capture := &fakeCapture{gateDecisions: map[OCREditionKey]OCRGateDecision{{Code: "fw-alpha", Version: "v1"}: decision}}
	opts := RunOptions{ParserTable: table, OCRCapture: capture, PDFRuntime: &fakePDFRuntime{}}
	return base, source, capture, opts, waiver
}

func TestRunStepCorrectedOCRUsesSnapshotFour(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision OCRGateDecision
		want     string
	}{
		{"corrected", OCRGateDecision{Admitted: true, Corrected: true, Pages: []string{"corrected", ""}}, "ocr_agent_corrected"},
		{"Vision", OCRGateDecision{Admitted: true, Flagged: true, Pages: []string{"vision", ""}}, "ocr"},
		{"blocked", OCRGateDecision{}, "ocr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, source, capture, opts, waiver := correctedOCRRun(t, tc.decision)
			request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			require.Equal(t, 2, capture.request.Selection)
			require.Equal(t, waiver, capture.request.Waivers)
			frozen, err := readSnapshotParseInputs(base, opts.ParserTable)
			require.NoError(t, err)
			require.Equal(t, 4, frozen.manifest.Recipe.Version)
			require.Equal(t, json.Number("2"), frozen.manifest.Recipe.Parameters["ocr_selection"])
			require.NoError(t, testRunStep(context.Background(), base, "parse", request, source, &bytes.Buffer{}, nil, nil, opts))
			require.Equal(t, 2, capture.gateSelection)
			require.Equal(t, 2, capture.verifyVersion)
			var m manifest
			raw, err := os.ReadFile(filepath.Join(base, "parse", "manifest.json"))
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &m))
			require.Equal(t, 8, m.Recipe.Version)
			require.EqualValues(t, 2, m.Recipe.Parameters["ocr_gate"])
			require.EqualValues(t, 1, m.Recipe.Parameters["ocr_waivers"])
			catalogs := readRows[catalog](t, filepath.Join(base, "parse", "catalogs.jsonl"))
			require.Len(t, catalogs, 2)
			require.Equal(t, "fw-alpha", catalogs[0].Code)
			require.Equal(t, tc.want, catalogs[0].TextSource)
			require.Equal(t, "structured", catalogs[1].TextSource)
			var out bytes.Buffer
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &out, nil, nil, opts))
			require.Contains(t, out.String(), "snapshot skipped")
			require.NoError(t, testRunStep(context.Background(), base, "parse", request, source, &out, nil, nil, opts))
			require.Contains(t, out.String(), "parse skipped")
		})
	}
}

func TestRunStepCorrectedOCRRejectsMixedPair(t *testing.T) {
	base, source, _, opts, _ := correctedOCRRun(t, OCRGateDecision{Admitted: true, Corrected: true, Pages: []string{"corrected", ""}})
	request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
	for _, step := range []string{"snapshot", "parse"} {
		require.NoError(t, testRunStep(context.Background(), base, step, request, source, &bytes.Buffer{}, nil, nil, opts))
	}
	path := filepath.Join(base, "parse", "manifest.json")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	changed := []byte(strings.NewReplacer(`"version":8`, `"version":6`, `"ocr_gate":2`, `"ocr_gate":1`, "controls/2", "controls/1").Replace(string(raw)))
	require.NotEqual(t, raw, changed)
	require.NoError(t, os.WriteFile(path, changed, 0600))
	err = testRunStep(context.Background(), base, "relate", request, source, &bytes.Buffer{}, nil, nil, opts)
	require.ErrorContains(t, err, "inputs or recipe changed")
}

func TestCatalogTextSourcesAtLoad(t *testing.T) {
	data := []byte("synthetic pdf")
	ocrVersion := registry.Framework{Code: "invented", Version: "1", Parser: "invented", ParseSource: "source.pdf", Files: []registry.File{{Path: "source.pdf", Role: "text", Format: "pdf", SHA256: digest(data), Size: int64(len(data))}}}
	other := registry.Framework{Code: "other", Version: "1", Parser: "catalogish", ParseSource: "other.json", Files: []registry.File{{Path: "other.json", Role: "catalog", Format: "json", SHA256: digest([]byte("other"))}}}
	unused := func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }
	table := parse.Table{"invented": {Revision: "1", SourceSHA: digest(data), Role: "text", Format: "pdf", OCRPages: true, Parse: unused}, "catalogish": {Revision: "1", SourceSHA: digest([]byte("other")), Role: "catalog", Format: "json", Catalog: func([]byte, string, string, *int) (*parse.Result, error) { return nil, nil }}}
	reg := &registry.Registry{ParserTable: table, Frameworks: []registry.Framework{ocrVersion, other}}
	key := OCREditionKey{Code: "invented", Version: "1"}
	for _, tc := range []struct {
		name     string
		decision OCRGateDecision
		catalogs []catalog
		err      string
	}{
		{"Vision", OCRGateDecision{Admitted: true}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr"}, {Code: "other", Version: "1", TextSource: "structured"}}, ""},
		{"blocked", OCRGateDecision{}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr"}, {Code: "other", Version: "1", TextSource: "structured"}}, ""},
		{"corrected", OCRGateDecision{Admitted: true, Corrected: true}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr_agent_corrected"}, {Code: "other", Version: "1", TextSource: "structured"}}, ""},
		{"corrected labeled Vision", OCRGateDecision{Admitted: true, Corrected: true}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr"}, {Code: "other", Version: "1", TextSource: "structured"}}, "catalog text source mismatch"},
		{"Vision labeled corrected", OCRGateDecision{Admitted: true}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr_agent_corrected"}, {Code: "other", Version: "1", TextSource: "structured"}}, "catalog text source mismatch"},
		{"other source", OCRGateDecision{Admitted: true}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr"}, {Code: "other", Version: "1", TextSource: "pdf_text"}}, "catalog text source mismatch"},
		{"missing text source", OCRGateDecision{Admitted: true}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr"}, {Code: "other", Version: "1"}}, "catalog text source mismatch"},
		{"missing catalog", OCRGateDecision{Admitted: true}, []catalog{{Code: "invented", Version: "1", TextSource: "ocr"}}, "catalog editions mismatch"},
		{"reordered catalogs", OCRGateDecision{Admitted: true}, []catalog{{Code: "other", Version: "1", TextSource: "structured"}, {Code: "invented", Version: "1", TextSource: "ocr"}}, "catalog editions mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := &fakeCapture{gateDecisions: map[OCREditionKey]OCRGateDecision{key: tc.decision}}
			frozen := &snapshotParseInputs{registry: reg, manifest: manifest{Recipe: recipe{Version: 4}}, ocr: capture, outputs: map[string]string{}, files: map[string][]byte{}, hashes: map[string]string{}, loaded: map[string]bool{}}
			err := verifyCatalogTextSources(frozen, tc.catalogs)
			if tc.err == "" {
				require.NoError(t, err)
				require.Equal(t, 2, capture.gateSelection)
				return
			}
			require.ErrorContains(t, err, tc.err)
		})
	}
	frozen := &snapshotParseInputs{registry: reg, manifest: manifest{Recipe: recipe{Version: 3}}, outputs: map[string]string{}, files: map[string][]byte{}, hashes: map[string]string{}, loaded: map[string]bool{}}
	require.NoError(t, verifyCatalogTextSources(frozen, []catalog{{Code: "invented", Version: "1"}, {Code: "other", Version: "1"}}))
	require.Error(t, verifyCatalogTextSources(frozen, []catalog{{Code: "invented", Version: "1", TextSource: "ocr"}, {Code: "other", Version: "1"}}))
}

func TestRunStepCorrectedOCRBuildAppliesTheSchemaOfItsProvenance(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision OCRGateDecision
	}{
		{"Vision", OCRGateDecision{Admitted: true, Pages: []string{"vision", ""}}},
		{"corrected", OCRGateDecision{Admitted: true, Corrected: true, Pages: []string{"corrected", ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, source, capture, opts, _ := correctedOCRRun(t, tc.decision)
			opts.projectDownstream = syntheticDownstreamProjector
			opts.inspectRestored = syntheticRestoredInspector
			request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR"), Rel: "20990101"}
			for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
				require.NoError(t, testRunStep(context.Background(), base, step, request, source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts), step)
			}
			calls := capture.gateCalls
			require.NoError(t, testRunStep(context.Background(), base, "build", request, source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts))
			require.Greater(t, capture.gateCalls, calls)
			hash, err := schema.SchemaSHA256(buildSchemaVersion, embedding.DocumentRecipe1().Dimensions)
			require.NoError(t, err)
			for _, name := range []string{"manifest.json", "build.json"} {
				raw, readErr := os.ReadFile(filepath.Join(base, "build", name))
				require.NoError(t, readErr)
				var m struct {
					Recipe recipe `json:"recipe"`
				}
				require.NoError(t, json.Unmarshal(raw, &m))
				require.EqualValues(t, buildSchemaVersion, m.Recipe.Parameters["schema_version"], name)
				require.Equal(t, hash, m.Recipe.Parameters["schema_sha256"], name)
				require.Equal(t, RecipeSHA256(buildRecipe()), RecipeSHA256(m.Recipe), name)
			}
			var out bytes.Buffer
			require.NoError(t, testRunStep(context.Background(), base, "build", request, source, &out, fakeEmbedder{}, fakeDatabase{}, opts))
			require.Contains(t, out.String(), "build skipped")
			capture.gateDecisions = map[OCREditionKey]OCRGateDecision{{Code: "fw-alpha", Version: "v1"}: {Admitted: true, Corrected: !tc.decision.Corrected, Pages: []string{"other", ""}}}
			before := directoryDigests(t, filepath.Join(base, "build"))
			out.Reset()
			require.ErrorContains(t, testRunStep(context.Background(), base, "build", request, source, &out, fakeEmbedder{}, fakeDatabase{}, opts), "catalog text source mismatch")
			require.NotContains(t, out.String(), "build skipped")
			require.Equal(t, before, directoryDigests(t, filepath.Join(base, "build")))
			require.NoError(t, os.RemoveAll(filepath.Join(base, "build")))
			request.RunID = "invented-again"
			require.ErrorContains(t, testRunStep(context.Background(), base, "build", request, source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts), "catalog text source mismatch")
		})
	}
}

func TestDecodeCatalogsParseSevenShape(t *testing.T) {
	good := `{"code":"a","version":"1","text_source":"ocr","nodes":[]}` + "\n"
	rows, err := decodeCatalogs([]byte(good+good), 2)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, line := range []string{
		`{"code":"a","version":"1","text_source":"ocr","text_source":"ocr_agent_corrected","nodes":[]}`,
		`{"code":"a","version":"1","Text_Source":"ocr","nodes":[]}`,
		`{"code":"a","version":"1","text_source":"ocr","TEXT_SOURCE":"ocr_agent_corrected","nodes":[]}`,
		`{"code":"a","version":"1","nodes":[]}`,
		`{"code":"a","version":"1","text_source":"ocr","nodes":[],"extra":1}`,
	} {
		_, err = decodeCatalogs([]byte(good+line+"\n"), 2)
		require.Error(t, err, line)
	}
	_, err = decodeCatalogs([]byte(`{"code":"a","version":"1","nodes":[]}`+"\n"), 1)
	require.NoError(t, err)
}

func TestSnapshotFourUsesOneRegistryRead(t *testing.T) {
	base, source, capture, opts, _ := correctedOCRRun(t, OCRGateDecision{})
	chosen, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	plain := bytes.Replace(chosen, []byte("schema_version: 3"), []byte("schema_version: 9"), 1)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", plain, 0600))
	out := filepath.Join(base, "snapshot-once")
	require.NoError(t, os.Mkdir(out, 0700))
	out, err = checkedDir(out)
	require.NoError(t, err)
	_, err = snapshotWithRegistry(context.Background(), out, source, os.Getenv("FRAMEWORKS_WORK_DIR"), opts.ParserTable, newStagedOutputs(out), newRunRecipePair(), capture, nil, chosen)
	require.NoError(t, err)
	frozen, err := os.ReadFile(filepath.Join(out, "sources", "frameworks.yaml"))
	require.NoError(t, err)
	require.Equal(t, chosen, frozen)
	require.Equal(t, chosen, capture.request.Registry)
	without := bytes.Replace(chosen, []byte(correctedOCRRegistry), []byte("    parse_source: fw-alpha.json\n"), 1)
	require.NotEqual(t, chosen, without)
	other := filepath.Join(base, "snapshot-without")
	require.NoError(t, os.Mkdir(other, 0700))
	other, err = checkedDir(other)
	require.NoError(t, err)
	_, err = snapshotWithRegistry(context.Background(), other, source, os.Getenv("FRAMEWORKS_WORK_DIR"), inventedTable(), newStagedOutputs(other), newRunRecipePair(), capture, nil, without)
	require.NoError(t, err)
}

func TestReadSnapshotFourAllowsNonOCRParser(t *testing.T) {
	base, source, _, opts, _ := correctedOCRRun(t, OCRGateDecision{})
	request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	path := filepath.Join(base, "snapshot", "sources", "frameworks.yaml")
	frozen, err := os.ReadFile(path)
	require.NoError(t, err)
	without := bytes.Replace(frozen, []byte(correctedOCRRegistry), []byte("    parse_source: fw-alpha.json\n"), 1)
	require.NotEqual(t, frozen, without)
	require.NoError(t, os.WriteFile(path, without, 0600))
	raw, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	m["inputs"].(map[string]any)["sources/frameworks.yaml"] = digest(without)
	m["outputs"].(map[string]any)["sources/frameworks.yaml"] = digest(without)
	raw, err = json.Marshal(m)
	require.NoError(t, err)
	_, err = readSnapshotWithManifest(base, inventedTable(), raw)
	require.NoError(t, err)
}

func directoryDigests(t *testing.T, dir string) map[string]string {
	t.Helper()
	digests := map[string]string{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		digests[path] = digest(data) + info.ModTime().String()
		return nil
	}))
	require.NotEmpty(t, digests)
	return digests
}
