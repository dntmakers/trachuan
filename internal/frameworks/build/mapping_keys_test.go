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
	"github.com/xuri/excelize/v2"
)

func sealTestParseManifest(t *testing.T, base string) {
	t.Helper()
	dir := filepath.Join(base, "parse")
	path := filepath.Join(dir, "manifest.json")
	_ = os.Remove(path)
	outputs, err := outputHashes(dir)
	require.NoError(t, err)
	frozen := testStepSnapshot(t, base, parse.Default())
	r, err := pdfParseRecipe(frozen.registry, "", parse.Default())
	require.NoError(t, err)
	raw, err := json.Marshal(manifest{Recipe: r, Outputs: outputs})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
}

func testCSFWorkbook(t *testing.T, refs string) []byte {
	t.Helper()
	f := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, f.Close()) })
	require.NoError(t, f.SetSheetName("Sheet1", "CSF 2.0"))
	rows := [][]string{{}, {}, {"EXAMPLE (XX): invented", "", "", "", refs}}
	for i, row := range rows {
		for j, cell := range row {
			name, err := excelize.CoordinatesToCellName(j+1, i+1)
			require.NoError(t, err)
			require.NoError(t, f.SetCellValue("CSF 2.0", name, cell))
		}
	}
	buf, err := f.WriteToBuffer()
	require.NoError(t, err)
	return buf.Bytes()
}

func TestRelate_DropsInvalidBusinessKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		refs string
	}{
		{"publisher document", "Invented Publisher Document: A-2"},
		{"unregistered code", "fw-unregistered: A-2"},
		{"long citation", "BetaRef: " + strings.Repeat("X", 65)},
		{"malformed version", "BetaRef 1..0: A-2"},
		{"normalized self-link", "AlphaRef: xx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			home := filepath.Join(root, "home")
			require.NoError(t, os.Mkdir(home, 0700))
			t.Setenv("HOME", home)
			source := filepath.Join(root, "source")
			work := filepath.Join(root, "work")
			require.NoError(t, os.MkdirAll(filepath.Join(source, "trachuan"), 0700))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "sources"), 0700))
			t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
			t.Setenv("FRAMEWORKS_WORK_DIR", work)
			t.Setenv("TMPDIR", root)

			csfData := testCSFWorkbook(t, tc.refs)
			require.NoError(t, os.WriteFile(filepath.Join(source, "fw-alpha.xlsx"), csfData, 0600))
			betaData := []byte(`{"catalog":{"groups":[{"id":"a","title":"Group","controls":[{"id":"a-2","title":"Control","parts":[{"prose":"body"}]}]}]}}`)
			require.NoError(t, os.WriteFile(filepath.Join(source, "fw-beta.json"), betaData, 0600))

			var registry strings.Builder
			//nolint:misspell // Registry fields follow the design.
			fmt.Fprintf(&registry, "frameworks:\n  - code: fw-alpha\n    version: v1\n    name: Alpha\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    aliases:\n      - AlphaRef\n    citation_scheme: csf-category\n    parser: nist-csf-2-xlsx\n    expected_controls: 1\n    files:\n      - path: fw-alpha.xlsx\n        sha256: %s\n        size: %d\n        role: catalog\n        format: xlsx\n", digest(csfData), len(csfData))
			//nolint:misspell // Registry fields follow the design.
			fmt.Fprintf(&registry, "  - code: fw-beta\n    version: v1\n    name: Beta\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    aliases:\n      - BetaRef\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 2\n    files:\n      - path: fw-beta.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n", digest(betaData), len(betaData))
			require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(registry.String()), 0600))

			srcDir, workDir, err := prepare()
			require.NoError(t, err)
			base := filepath.Join(workDir, "20990101")
			require.NoError(t, os.MkdirAll(filepath.Join(base, "parse"), 0700))
			tmp := filepath.Join(base, "snapshot-tmp")
			require.NoError(t, os.MkdirAll(tmp, 0700))
			stage := newStagedOutputs(tmp)
			inputs, err := snapshotWithStage(context.Background(), tmp, srcDir, parse.Default(), stage)
			require.NoError(t, err)
			require.NoError(t, seal(tmp, filepath.Join(base, "snapshot"), legacySnapshotRecipe(), inputs, stage))
			require.NoError(t, parseStep(context.Background(), base, filepath.Join(base, "parse"), parse.Default()))
			sealTestParseManifest(t, base)

			dir := t.TempDir()
			require.NoError(t, relateStep(context.Background(), base, dir, testStepSnapshot(t, base, parse.Default())))
			edges, err := os.ReadFile(filepath.Join(dir, "edges.jsonl"))
			require.NoError(t, err)
			require.Empty(t, bytes.TrimSpace(edges))
			gaps := readRows[Gap](t, filepath.Join(dir, "gaps.jsonl"))
			require.Equal(t, []Gap{{Kind: "mapping_dropped", Code: "fw-alpha", Version: "v1", Count: 1}}, gaps)
		})
	}
}

func TestRelate_OldRecipeStopsResume(t *testing.T) {
	work := fixture(t)
	base := filepath.Join(work, "20990101")
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	path := filepath.Join(base, "relate/manifest.json")
	m := readRows[manifest](t, path)[0]
	m.Recipe.Version = 3
	data, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "unsupported relate recipe")
}
