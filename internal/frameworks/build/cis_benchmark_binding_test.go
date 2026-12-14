package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_Binding(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchgcpfoundation", "v5.0.1", "1")
}

func TestCISBenchmark_AWS(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchawsfoundations-v7-1-0-pdf", "cisbenchawsfoundations", "v7.1.0", "old")
}

func TestCISBenchmark_Azure(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchazurefoundations-v7-0-0-pdf", "cisbenchazurefoundations", "v7.0.0", "old")
}

func TestCISBenchmark_OCI(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchocifoundations-v3-1-2-pdf", "cisbenchocifoundations", "v3.1.2", "old")
}

func cisCheckBenchmarkBinding(t *testing.T, name, code, version, stale string) {
	t.Helper()
	const sentinel = "InventedPrivateSentinel"
	table := parse.Default()
	entry, ok := table.Requirements(name)
	require.True(t, ok, "missing benchmark binding")
	v := registry.Framework{Code: code, Version: version, Parser: name, CitationScheme: "cis-benchmark", ParseSource: "invented.pdf"}
	for _, mutation := range []string{"valid", "edition", "code", "amends", "role", "source", "unset", "digest", "format"} {
		t.Run(mutation, func(t *testing.T) {
			candidate := v
			candidate.Files = []registry.File{{Path: v.ParseSource, Role: "text", Format: "pdf", SHA256: entry.SourceSHA, Size: 1}}
			switch mutation {
			case "edition":
				candidate.Version = "v9.9.9"
			case "code":
				candidate.Code = sentinel
			case "amends":
				candidate.Amends = "v1"
			case "role":
				candidate.Files[0].Role = "catalog"
			case "source":
				candidate.ParseSource = sentinel
			case "unset":
				candidate.ParseSource = ""
			case "digest":
				candidate.Files[0].SHA256 = strings.Repeat("0", 64)
			case "format":
				candidate.Files[0].Format = "xlsx"
			}
			file, err := candidate.SelectedSource()
			if mutation == "valid" {
				require.NoError(t, err)
				require.Equal(t, candidate.Files[0], file)
				return
			}
			require.Error(t, err)
			require.NotContains(t, err.Error(), sentinel)
			require.Empty(t, file)
		})
	}
	t.Run("stale recipe", func(t *testing.T) {
		reg := &registry.Registry{Frameworks: []registry.Framework{v}}
		identity := strings.Repeat("a", 64)
		current, err := pdfParseRecipe(reg, identity, table)
		require.NoError(t, err)
		previousTable := table.Clone()
		entry.Revision = stale
		previousTable[name] = entry
		previous, err := pdfParseRecipe(reg, identity, previousTable)
		require.NoError(t, err)
		base := t.TempDir()
		tmp, target := filepath.Join(base, "tmp"), filepath.Join(base, "parse")
		require.NoError(t, os.Mkdir(tmp, 0700))
		stage := newStagedOutputs(tmp)
		require.NoError(t, writeFile(tmp, "artifact", []byte("invented"), stage))
		require.NoError(t, seal(tmp, target, previous, nil, stage))
		require.NoError(t, validate(target, previous, nil))
		require.ErrorContains(t, validate(target, current, nil), "inputs or recipe changed")
	})
}
