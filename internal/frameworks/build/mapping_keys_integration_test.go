//go:build integration

package build

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestDatabase_LoadsEveryValidRelateEdge(t *testing.T) {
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

	csfData := testCSFWorkbook(t, "BetaRef: A-2\nBetaRef: Z-9\nISO/IEC 27001: 2029: Control 5.2")
	require.NoError(t, os.WriteFile(filepath.Join(source, "fw-alpha.xlsx"), csfData, 0600))
	betaData := []byte(`{"catalog":{"groups":[{"id":"a","title":"Group","controls":[{"id":"a-2","title":"Control","parts":[{"prose":"body"}]}]}]}}`)
	require.NoError(t, os.WriteFile(filepath.Join(source, "fw-beta.json"), betaData, 0600))
	isoData := []byte(`{"catalog":{"groups":[{"id":"a","title":"Annex","controls":[{"id":"a-5","title":"Clause","parts":[{"prose":"clause"}]}]}]}}`)
	require.NoError(t, os.WriteFile(filepath.Join(source, "iso.json"), isoData, 0600))

	var registry strings.Builder
	//nolint:misspell // Registry fields follow the design.
	fmt.Fprintf(&registry, "frameworks:\n  - code: fw-alpha\n    version: v1\n    name: Alpha\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: csf-category\n    parser: nist-csf-2-xlsx\n    expected_controls: 1\n    files:\n      - path: fw-alpha.xlsx\n        sha256: %s\n        size: %d\n        role: catalog\n        format: xlsx\n", digest(csfData), len(csfData))
	//nolint:misspell // Registry fields follow the design.
	fmt.Fprintf(&registry, "  - code: fw-beta\n    version: v1\n    name: Beta\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    aliases:\n      - BetaRef\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 2\n    files:\n      - path: fw-beta.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n", digest(betaData), len(betaData))
	//nolint:misspell // Registry fields follow the design.
	fmt.Fprintf(&registry, "  - code: iso27001\n    version: \"2022\"\n    name: ISO 27001\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    aliases:\n      - ISO/IEC 27001\n    citation_scheme: oscal-catalog\n    files:\n      - path: iso.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n", digest(isoData), len(isoData))
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(registry.String()), 0600))

	ctx := context.Background()
	require.NoError(t, testRun(ctx, "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	d, err := readTestDatabaseInputs(base, parse.Default())
	require.NoError(t, err)
	require.Len(t, d.edges, 3)

	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
	var count int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM control_mapping`).Scan(&count))
	require.Equal(t, len(d.edges), count)
	for _, edge := range d.edges {
		var resolved bool
		require.NoError(t, conn.QueryRow(ctx, `SELECT resolved FROM control_mapping WHERE from_code=$1 AND from_version=$2 AND from_citation=$3 AND to_code=$4 AND to_version=$5 AND to_citation=$6 AND relation=$7 AND source=$8`, edge.From.Code, edge.From.Version, edge.From.Citation, edge.Control.Code, edge.Control.Version, edge.Control.Citation, edge.Relation, edge.Source).Scan(&resolved))
		require.Equal(t, edge.Resolved, resolved)
	}
}
