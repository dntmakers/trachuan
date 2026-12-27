package build

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestCISBenchmark_CustomTableSnapshotAndTitles(t *testing.T) {
	fixture(t)
	source, err := checkedDir(os.Getenv("FRAMEWORKS_SOURCE_DIR"))
	require.NoError(t, err)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	data := []byte("invented")
	require.NoError(t, os.WriteFile(filepath.Join(source, "invented.pdf"), data, 0600))
	table := parse.Table{"invented-pdf": {Revision: "1", SourceSHA: digest(data), CitationScheme: "cis-benchmark", EditionCode: "invented", EditionVersion: "v1", FirstEdition: true, Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		return &parse.Result{Nodes: []parse.Node{{Citation: "A", Kind: "family", Parent: -1, Ordinal: 0}, {Citation: "A-2", Kind: "control", Parent: 0, Ordinal: 1}, {Citation: "A-2(1)", Kind: "enhancement", Parent: 1, Ordinal: 2}}}, nil
	}}}
	count := 3
	v := registry.Framework{Code: "invented", Version: "v1", Name: "Invented", Publisher: "Invented", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", Parser: "invented-pdf", ParseSource: "invented.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "invented.pdf", SHA256: digest(data), Size: int64(len(data)), Role: "text", Format: "pdf"}}}
	raw, err := yaml.Marshal(registry.Registry{Version: 2, Frameworks: []registry.Framework{v}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", raw, 0600))
	out := t.TempDir()
	_, err = snapshotWithRegistry(context.Background(), out, source, "", table, newStagedOutputs(out), recipePair{snapshot: 2, parse: 5}, nil, nil, raw)
	require.NoError(t, err)
	input := filepath.Join(t.TempDir(), "titles.csv")
	require.NoError(t, os.WriteFile(input, []byte("framework_code,version_label,citation_norm,title\ninvented,v1,A,Family\ninvented,v1,A-2,Control\ninvented,v1,A-2(1),Child\n"), 0600))
	require.NoError(t, ImportTitlesWithOptions(context.Background(), input, &recordingExtractor{}, table))
}

func TestCISBenchmark_RealSourcePathsReachIntegrityCheck(t *testing.T) {
	fixture(t)
	source, err := checkedDir(os.Getenv("FRAMEWORKS_SOURCE_DIR"))
	require.NoError(t, err)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	data := []byte("synthetic")
	require.NoError(t, os.WriteFile(filepath.Join(source, "invented.pdf"), data, 0600))
	id := "cisbenchocifoundations-v3-1-2-pdf"
	entry := parse.Default()[id]
	count := 1
	v := registry.Framework{Code: entry.EditionCode, Version: entry.EditionVersion, Name: "Invented", Publisher: "Invented", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", Parser: id, ParseSource: "invented.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "invented.pdf", SHA256: entry.SourceSHA, Size: int64(len(data)), Role: "text", Format: "pdf"}}}
	for _, mismatch := range []bool{false, true} {
		t.Run(fmt.Sprintf("mismatch=%t", mismatch), func(t *testing.T) {
			candidate := v
			if mismatch {
				candidate.Version = "v9"
			}
			raw, err := yaml.Marshal(registry.Registry{Version: 2, Frameworks: []registry.Framework{candidate}})
			require.NoError(t, err)
			require.NoError(t, os.WriteFile("sources/frameworks.yaml", raw, 0600))
			t.Run("snapshot", func(t *testing.T) {
				out := t.TempDir()
				_, runErr := snapshotWithRegistry(context.Background(), out, source, "", parse.Default(), newStagedOutputs(out), recipePair{snapshot: 2, parse: 5}, nil, nil, raw)
				checkCISSourceError(t, runErr, mismatch)
			})
			t.Run("titles", func(t *testing.T) {
				_, _, runErr := titleSources(context.Background(), nil, parse.Default(), nil)
				checkCISSourceError(t, runErr, mismatch)
			})
		})
	}
}

func checkCISSourceError(t *testing.T, err error, mismatch bool) {
	t.Helper()
	require.Error(t, err)
	var details string
	for e := err; e != nil; e = errors.Unwrap(e) {
		details += e.Error() + "\n"
	}
	if mismatch {
		require.NotContains(t, details, "source file integrity mismatch")
	} else {
		require.Contains(t, details, "source file integrity mismatch")
	}
}

func TestCISBenchmark_Binding(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchgcpfoundation", "v5.0.1", "3")
}

func TestCISBenchmark_AWS(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchawsfoundations-v7-1-0-pdf", "cisbenchawsfoundations", "v7.1.0", "1")
}

func TestCISBenchmark_Azure(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchazurefoundations-v7-0-0-pdf", "cisbenchazurefoundations", "v7.0.0", "1")
}

func TestCISBenchmark_AzureAIML(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchazureaiml-v1-0-0-pdf", "cisbenchazureaiml", "v1.0.0", "")
}

func TestCISBenchmark_AzureCompute(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchazurecompute-v2-0-1-pdf", "cisbenchazurecompute", "v2.0.1", "")
}

func TestCISBenchmark_AzureDatabase(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchazuredatabase-v2-0-1-pdf", "cisbenchazuredatabase", "v2.0.1", "")
}

func TestCISBenchmark_AzureStorage(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchazurestorage-v2-0-1-pdf", "cisbenchazurestorage", "v2.0.1", "")
}

func TestCISBenchmark_OCI(t *testing.T) {
	cisCheckBenchmarkBinding(t, "cisbenchocifoundations-v3-1-2-pdf", "cisbenchocifoundations", "v3.1.2", "1")
}

func cisCheckBenchmarkBinding(t *testing.T, name, code, version, stale string) {
	t.Helper()
	const sentinel = "InventedPrivateSentinel"
	table := parse.Default()
	entry, ok := table.Requirements(name)
	require.True(t, ok, "missing benchmark binding")
	v := registry.Framework{Code: code, Version: version, Parser: name, Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", ParseSource: "invented.pdf"}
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
			file, err := candidate.SelectedSourceWithTable(parse.Default())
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
		if stale == "" {
			entry.Revision = "99"
		} else {
			entry.Revision = stale
		}
		previousTable[name] = entry
		_, err = pdfParseRecipe(reg, identity, previousTable)
		require.Error(t, err)
		if stale == "" {
			return
		}
		previous := current
		previous.Parameters = steprecipe.NewParseParameters([]steprecipe.Binding{steprecipe.BindingFor(name, entry)}, identity).Map()
		base := t.TempDir()
		tmp, target := filepath.Join(base, "tmp"), filepath.Join(base, "parse")
		require.NoError(t, os.Mkdir(tmp, 0700))
		stage := newStagedOutputs(tmp)
		require.NoError(t, writeFile(tmp, "artifact", []byte("invented"), stage))
		require.NoError(t, seal(tmp, target, previous, nil, stage))
		require.NoError(t, new(runState).validateStep(base, "parse", previous, nil))
		require.ErrorContains(t, new(runState).validateStep(base, "parse", current, nil), "inputs or recipe changed")
	})
}

func TestCISBenchmark_EveryBinding(t *testing.T) {
	bindings := 0
	for id, entry := range parse.Default() {
		if entry.CitationScheme != "cis-benchmark" {
			continue
		}
		bindings++
		t.Run(id, func(t *testing.T) {
			cisCheckBenchmarkBinding(t, id, entry.EditionCode, entry.EditionVersion, "")
		})
	}
	require.GreaterOrEqual(t, bindings, 8)
}
