package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestRelate_StoresOnlyReleaseEvidence(t *testing.T) {
	for _, name := range []string{"unregistered framework", "unregistered version", "non-release version"} {
		t.Run(name, func(t *testing.T) {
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

			nistData := []byte(`{"catalog":{"groups":[{"id":"ac","title":"Access","controls":[{"id":"ac-1","title":"Policy","parts":[{"prose":"policy text"}]}]}]}}`)
			require.NoError(t, os.WriteFile(filepath.Join(source, "nist.json"), nistData, 0600))

			f := excelize.NewFile()
			t.Cleanup(func() { require.NoError(t, f.Close()) })
			require.NoError(t, f.SetSheetRow("Sheet1", "A1", &[]string{"Focal Document Element", "Reference Document Element", "Comments (Optional)"}))
			for _, cell := range []string{"A2", "A3"} {
				require.NoError(t, f.SetSheetRow("Sheet1", cell, &[]string{"AC-1", "5.2", "invented private evidence"}))
			}
			buffer, err := f.WriteToBuffer()
			require.NoError(t, err)
			olirData := buffer.Bytes()
			require.NoError(t, os.WriteFile(filepath.Join(source, "mapping.xlsx"), olirData, 0600))

			var registry strings.Builder
			//nolint:misspell // Registry fields follow the design.
			fmt.Fprintf(&registry, "frameworks:\n  - code: nist80053\n    version: r5\n    name: NIST 800-53\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 2\n    files:\n      - path: nist.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n      - path: mapping.xlsx\n        sha256: %s\n        size: %d\n        role: mapping workbook\n        format: xlsx\n        parser: nist-olir\n", digest(nistData), len(nistData), digest(olirData), len(olirData))
			if name != "unregistered framework" {
				isoData := []byte(`{"catalog":{"groups":[{"id":"a","title":"Annex","controls":[{"id":"a-5","title":"Clause","parts":[{"prose":"clause text"}]}]}]}}`)
				require.NoError(t, os.WriteFile(filepath.Join(source, "iso.json"), isoData, 0600))
				version := "2021"
				parser := "nist-oscal-800-53"
				if name == "non-release version" {
					version = "2022"
					parser = ""
				}
				//nolint:misspell // Registry fields follow the design.
				fmt.Fprintf(&registry, "  - code: iso27001\n    version: %s\n    name: ISO 27001\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: oscal-catalog\n", version)
				if parser != "" {
					fmt.Fprintf(&registry, "    parser: %s\n    expected_controls: 2\n", parser)
				}
				fmt.Fprintf(&registry, "    files:\n      - path: iso.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n", digest(isoData), len(isoData))
			}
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
			rawEdges, err := os.ReadFile(filepath.Join(dir, "edges.jsonl"))
			require.NoError(t, err)
			edges, err := decodeEdgesV3(rawEdges)
			require.NoError(t, err)
			if name == "unregistered framework" {
				require.Empty(t, edges)
				require.Equal(t, []Gap{{Kind: "mapping_dropped", Code: "nist80053", Version: "r5", Count: 2}}, readRows[Gap](t, filepath.Join(dir, "gaps.jsonl")))
			} else {
				require.Len(t, edges, 1)
				require.Nil(t, edges[0].Evidence)
				require.False(t, edges[0].Resolved)
				require.Equal(t, &relate.Key{Code: "iso27001", Version: "2022", Citation: "5.2"}, edges[0].Control)
				citation := "AC-1"
				require.Equal(t, []Gap{{Kind: "mapping_unresolved", Code: "nist80053", Version: "r5", Citation: &citation, Count: 1}}, readRows[Gap](t, filepath.Join(dir, "gaps.jsonl")))
			}
		})
	}
}
