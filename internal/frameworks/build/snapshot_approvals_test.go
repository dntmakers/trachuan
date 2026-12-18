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

	"github.com/stretchr/testify/require"
)

const visionV2OCRRegistry = "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 2\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      vision_terms: invented-vision\n      checkers:\n        - checker_recipe: agent-sol/framework-ocr-check-agent-1\n          checker_terms: coding-agents-2026-11-30\n"

func writeOCRApprovals(t *testing.T, body string) []byte {
	t.Helper()
	data := []byte("schema_version: 1\n" + body)
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan", "ocr-approvals.yaml"), data, 0600))
	return data
}

func snapshotManifestMap(t *testing.T, base string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	return m
}

func TestRunStepVisionOCRSelectsSnapshotFour(t *testing.T) {
	for _, tc := range []struct{ name, block string }{{"Vision v1", legacyOCRRegistry}, {"Vision v2", visionV2OCRRegistry}} {
		t.Run(tc.name, func(t *testing.T) {
			base, source, capture, opts, _ := ocrRegistryRun(t, tc.block, OCRGateDecision{})
			request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			require.Equal(t, 2, capture.request.Selection)
			require.Nil(t, capture.request.Approvals)
			m := snapshotManifestMap(t, base)
			require.EqualValues(t, 4, m["recipe"].(map[string]any)["version"])
			inputs := m["inputs"].(map[string]any)
			value, bound := inputs[ocrApprovalsInput]
			require.True(t, bound)
			require.Nil(t, value)
			require.NotContains(t, m["outputs"].(map[string]any), ocrApprovalsInput)
			var out bytes.Buffer
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &out, nil, nil, opts))
			require.Contains(t, out.String(), "snapshot skipped")
			require.NoError(t, testRunStep(context.Background(), base, "parse", request, source, &bytes.Buffer{}, nil, nil, opts))
			require.Equal(t, 2, capture.gateSelection)
			require.Nil(t, capture.gateApprovals)
			parsed := readRows[catalog](t, filepath.Join(base, "parse", "catalogs.jsonl"))
			require.Equal(t, "fw-alpha", parsed[0].Code)
			require.Empty(t, parsed[0].Nodes)
			require.Equal(t, "ocr", parsed[0].TextSource)
			require.Contains(t, readRows[Gap](t, filepath.Join(base, "parse", "gaps.jsonl")), Gap{Kind: "ocr_blocked", Code: "fw-alpha", Version: "v1", Count: 1})
			raw, err := os.ReadFile(filepath.Join(base, "parse", "manifest.json"))
			require.NoError(t, err)
			var parseManifest manifest
			require.NoError(t, json.Unmarshal(raw, &parseManifest))
			require.Equal(t, 7, parseManifest.Recipe.Version)
		})
	}
}

func TestSnapshotFourFreezesApprovals(t *testing.T) {
	base, source, capture, opts, _ := ocrRegistryRun(t, legacyOCRRegistry, OCRGateDecision{Admitted: true, Pages: []string{"vision", ""}})
	sealed := writeOCRApprovals(t, "approvals: []\n")
	request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	require.Equal(t, sealed, capture.request.Approvals)
	m := snapshotManifestMap(t, base)
	require.Equal(t, digest(sealed), m["inputs"].(map[string]any)[ocrApprovalsInput])
	require.Equal(t, digest(sealed), m["outputs"].(map[string]any)[ocrApprovalsInput])
	frozen, err := os.ReadFile(filepath.Join(base, "snapshot", ocrApprovalsInput))
	require.NoError(t, err)
	require.Equal(t, sealed, frozen)
	live := writeOCRApprovals(t, "approvals: []\n# replaced\n")
	capture.approvedBy = sealed
	require.NoError(t, testRunStep(context.Background(), base, "parse", request, source, &bytes.Buffer{}, nil, nil, opts))
	require.Equal(t, sealed, capture.gateApprovals)
	parsed := readRows[catalog](t, filepath.Join(base, "parse", "catalogs.jsonl"))
	require.Equal(t, "fw-alpha", parsed[0].Code)
	require.NotEmpty(t, parsed[0].Nodes)
	require.NotContains(t, readRows[Gap](t, filepath.Join(base, "parse", "gaps.jsonl")), Gap{Kind: "ocr_blocked", Code: "fw-alpha", Version: "v1", Count: 1})
	reader, err := readSnapshotParseInputs(base, opts.ParserTable)
	require.NoError(t, err)
	reader.ocr = capture
	catalogs := readRows[catalog](t, filepath.Join(base, "parse", "catalogs.jsonl"))
	capture.gateApprovals = nil
	require.NoError(t, verifyCatalogTextSources(reader, catalogs))
	require.Equal(t, sealed, capture.gateApprovals)
	next := filepath.Join(filepath.Dir(base), "20990102")
	require.NoError(t, os.MkdirAll(next, 0700))
	next, err = checkedDir(next)
	require.NoError(t, err)
	require.NoError(t, testRunStep(context.Background(), next, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	require.Equal(t, live, capture.request.Approvals)
}

func TestSnapshotFourRequiresApprovalKey(t *testing.T) {
	base, source, _, opts, _ := ocrRegistryRun(t, legacyOCRRegistry, OCRGateDecision{})
	request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	m := snapshotManifestMap(t, base)
	delete(m["inputs"].(map[string]any), ocrApprovalsInput)
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "manifest.json"), raw, 0600))
	for _, step := range []string{"snapshot", "parse"} {
		require.ErrorContains(t, testRunStep(context.Background(), base, step, request, source, &bytes.Buffer{}, nil, nil, opts), "approval input", step)
	}
}

func TestLegacyPairsIgnoreApprovals(t *testing.T) {
	for _, pair := range []recipePair{{2, 5}, {3, 6}} {
		t.Run(fmt.Sprintf("%d-%d", pair.snapshot, pair.parse), func(t *testing.T) {
			block := legacyOCRRegistry
			if pair.snapshot == 2 {
				block = "    parse_source: fw-alpha.json\n"
			}
			base, source, capture, opts, _ := ocrRegistryRun(t, block, OCRGateDecision{Admitted: true, Pages: []string{"vision", ""}})
			if pair.snapshot == 2 {
				opts.ParserTable = inventedTable()
				opts.PDFRuntime = &fakePDFRuntime{identity: strings.Repeat("a", 64)}
			}
			opts.recipePair = pair
			writeOCRApprovals(t, "approvals: []\n")
			request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			m := snapshotManifestMap(t, base)
			require.NotContains(t, m["inputs"].(map[string]any), ocrApprovalsInput)
			require.NotContains(t, m["outputs"].(map[string]any), ocrApprovalsInput)
			require.NoFileExists(t, filepath.Join(base, "snapshot", ocrApprovalsInput))
			require.Nil(t, capture.request.Approvals)
			require.NoError(t, testRunStep(context.Background(), base, "parse", request, source, &bytes.Buffer{}, nil, nil, opts))
			require.Nil(t, capture.gateApprovals)
			if pair.snapshot == 3 {
				require.Equal(t, 1, capture.gateSelection)
			}
			m["inputs"].(map[string]any)[ocrApprovalsInput] = nil
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			_, err = readSnapshotWithManifest(base, opts.ParserTable, raw)
			require.ErrorContains(t, err, "approval input")
		})
	}
}

func TestSnapshotApprovalSizeBound(t *testing.T) {
	for _, size := range []int{16 * 1024 * 1024, 16*1024*1024 + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			base, source, capture, opts, _ := ocrRegistryRun(t, legacyOCRRegistry, OCRGateDecision{})
			require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "ocr-approvals.yaml"), bytes.Repeat([]byte(" "), size), 0600))
			out := filepath.Join(base, "snapshot-bound")
			require.NoError(t, os.Mkdir(out, 0700))
			out, err := checkedDir(out)
			require.NoError(t, err)
			_, err = snapshotWithCapture(context.Background(), out, source, os.Getenv("FRAMEWORKS_WORK_DIR"), opts.ParserTable, newStagedOutputs(out), newRunRecipePair(), capture, nil)
			if size > 16*1024*1024 {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Len(t, capture.request.Approvals, size)
		})
	}
}

func TestSnapshotLoad_RejectsOversizedSealedApprovals(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "trachuan"), 0700))
	data := bytes.Repeat([]byte(" "), 16*1024*1024+1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, ocrApprovalsInput), data, 0600))
	frozen := &snapshotParseInputs{dir: dir, manifest: manifest{Recipe: recipe{Version: 4}}, outputs: map[string]string{ocrApprovalsInput: digest(data)}, files: map[string][]byte{}, hashes: map[string]string{}, loaded: map[string]bool{}}
	_, err := frozen.read(ocrApprovalsInput, true)
	require.Error(t, err)
}

func TestSnapshotResume_RefusesOversizedFrozenApprovals(t *testing.T) {
	base, source, _, opts, _ := ocrRegistryRun(t, legacyOCRRegistry, OCRGateDecision{})
	writeOCRApprovals(t, "approvals: []\n")
	request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR")}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	oversized := bytes.Repeat([]byte(" "), MaxOCRApprovalBytes+1)
	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", ocrApprovalsInput), oversized, 0600))
	m := snapshotManifestMap(t, base)
	m["inputs"].(map[string]any)[ocrApprovalsInput] = digest(oversized)
	m["outputs"].(map[string]any)[ocrApprovalsInput] = digest(oversized)
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "manifest.json"), raw, 0600))
	for _, step := range []string{"snapshot", "parse"} {
		require.ErrorContains(t, testRunStep(context.Background(), base, step, request, source, &bytes.Buffer{}, nil, nil, opts), "exceeds size limit", step)
	}
	_, err = outputHashes(filepath.Join(base, "snapshot"))
	require.ErrorContains(t, err, "exceeds size limit")
	_, err = snapshotInputsWithMode(filepath.Join(base, "snapshot"), opts.ParserTable, 4)
	require.ErrorContains(t, err, "exceeds size limit")
}

func TestReadOCRPrivateFileMessages(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer func() { _ = root.Close() }()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large.yaml"), bytes.Repeat([]byte(" "), MaxOCRWaiverBytes+1), 0600))
	_, err = ReadOCRWaiver(root, "large.yaml")
	require.EqualError(t, err, "invalid OCR waiver file")
	_, err = ReadOCRApprovals(root, "large.yaml")
	require.EqualError(t, err, "invalid OCR approval file")
}
