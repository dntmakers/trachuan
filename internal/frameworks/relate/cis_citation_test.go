package relate

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_Citation(t *testing.T) {
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "invented", Version: "v1", CitationScheme: "cis-benchmark", Aliases: []string{"Invented Benchmark"}}}}
	code, version, ok := ResolveVersion(reg, "invented benchmark", "v1")
	require.True(t, ok)
	require.Equal(t, "invented", code)
	require.Equal(t, "v1", version)
	_, _, ok = ResolveVersion(reg, "invented benchmark", "v1.9")
	require.False(t, ok)
	require.Equal(t, "1.1", NormalizeCitation(reg, Key{Code: code, Version: version, Citation: "1 . 1"}))
	catalogs := map[string]*parse.Result{"invented:v1": {Nodes: []parse.Node{{Citation: "1.1"}}}}
	require.True(t, canonicalReviewed(reg, catalogs, Key{code, version, "1.1"}))
	for _, citation := range []string{"1 . 1", "01.1", "1.", "1.0"} {
		require.False(t, canonicalReviewed(reg, catalogs, Key{code, version, citation}))
	}
}
