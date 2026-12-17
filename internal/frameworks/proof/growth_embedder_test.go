//go:build frameworksproof

package proof

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func assertUnitVector(t *testing.T, values []float32, dims int) {
	t.Helper()
	require.Len(t, values, dims)
	sum := 0.0
	for _, v := range values {
		require.False(t, math.IsNaN(float64(v)) || math.IsInf(float64(v), 0))
		sum += float64(v) * float64(v)
	}
	require.InDelta(t, 1.0, math.Sqrt(sum), 0.001)
}

func TestGrowthEmbedders_DocumentAndQueryContract(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)

	doc, query, err := NewGrowthEmbedders(fixture)
	require.NoError(t, err)
	require.Equal(t, embedding.StageRecipeHash(embedding.DocumentRecipe1()), doc.Recipe())
	require.NoError(t, doc.Check(t.Context()))

	qRecipe, err := query.Recipe(t.Context())
	require.NoError(t, err)
	require.Equal(t, embedding.QueryRecipe1(), qRecipe)

	dims := embedding.QueryRecipe1().Dimensions
	for _, c := range fixture.CalibrationCases {
		vec, embedErr := query.Embed(t.Context(), c.Question)
		require.NoError(t, embedErr)
		require.Equal(t, 4, vec.TokenCount)
		require.Equal(t, embedding.QueryRecipe1().Hash(), vec.RecipeHash)
		assertUnitVector(t, vec.Values, dims)
	}
	for _, p := range fixture.Probes {
		vec, embedErr := query.Embed(t.Context(), p.Question)
		require.NoError(t, embedErr)
		require.Equal(t, 4, vec.TokenCount)
		require.Equal(t, embedding.QueryRecipe1().Hash(), vec.RecipeHash)
		assertUnitVector(t, vec.Values, dims)
		first := vec.Values[0]
		vec.Values[0] = 99
		again, embedErr := query.Embed(t.Context(), p.Question)
		require.NoError(t, embedErr)
		require.Equal(t, first, again.Values[0])
	}

	_, err = query.Embed(t.Context(), "undeclared growth query")
	require.Error(t, err)

	chunks := []build.Chunk{
		{Index: "public", DocumentKey: "fwp:fw-free-alpha:1", Ordinal: 0, Citation: "F-1", Content: "F-1\ncontrol\nInvented quartz assurance"},
		{Index: "body", DocumentKey: "fw:fw-free-alpha:1", Ordinal: 0, Citation: "F-1", ChunkIndex: 0, ContextPrefix: "Invented fw-free-alpha 1\nF > F-1", Content: "Invented quartz assurance safeguard for free alpha."},
	}
	resPub, err := doc.Build(t.Context(), "fwp:fw-free-alpha:1", chunks[:1], "chunkhash")
	require.NoError(t, err)
	require.Equal(t, 1, resPub.Rows)
	require.Len(t, resPub.Vectors, dims*4)
	artPub := build.EmbedArtifact{Index: resPub.Index, Vectors: resPub.Vectors}
	require.NoError(t, doc.Validate(t.Context(), artPub, "fwp:fw-free-alpha:1", chunks[:1], "chunkhash"))
	rows, err := doc.Read(t.Context(), artPub, "fwp:fw-free-alpha:1", chunks[:1], "chunkhash")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 4, rows[0].TokenCount)
	assertUnitVector(t, rows[0].Values, dims)

	require.Error(t, doc.Validate(t.Context(), artPub, "fwp:fw-free-alpha:1", chunks[:1], "wronghash"))
	_, err = doc.Build(t.Context(), "fwp:fw-free-alpha:1", []build.Chunk{{Index: "public", DocumentKey: "fwp:fw-free-alpha:1", Ordinal: 0, Citation: "MISSING"}}, "chunkhash")
	require.Error(t, err)
}

func TestGrowthEmbedders_RejectsServiceFixture(t *testing.T) {
	raw, err := json.Marshal(minimalServiceFixtureMap())
	require.NoError(t, err)
	fixture, err := DecodePrivateFreeFixture(raw)
	require.NoError(t, err)
	_, _, err = NewGrowthEmbedders(fixture)
	require.Error(t, err)
}

func TestGrowthParserTable_CustomCISBindingsAndCloneIsolation(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	base, ok := fixture.Prefix("base")
	require.True(t, ok)

	defaultsBefore := len(parse.Default())
	table, files, err := GrowthParserTable(base.Editions)
	require.NoError(t, err)
	require.NoError(t, table.Validate())
	require.Len(t, parse.Default(), defaultsBefore)

	cisCount, oscalCount := 0, 0
	for _, ed := range base.Editions {
		sourceName := growthSourceFileName(ed)
		raw, exists := files[sourceName]
		require.True(t, exists, "missing source for %s", ed.ID)
		sha := fmt.Sprintf("%x", sha256.Sum256(raw))
		expected := len(ed.Controls)
		if ed.CitationScheme == "cis-benchmark" {
			cisCount++
			_, inDefault := parse.Default()[ed.ParserID]
			require.False(t, inDefault)
			entry, ok := table.Requirements(ed.ParserID)
			require.True(t, ok)
			require.Equal(t, "cis-benchmark", entry.CitationScheme)
			require.Equal(t, ed.Code, entry.EditionCode)
			require.Equal(t, ed.Version, entry.EditionVersion)
			require.Equal(t, ed.ParserRevision, entry.Revision)
			require.Equal(t, sha, entry.SourceSHA)
			require.Equal(t, ed.FirstEdition, entry.FirstEdition)
			parsed, parseErr := table.ParsePDF(ed.ParserID, parse.PDFInputs{Layout: []string{string(raw)}}, sha, &expected)
			require.NoError(t, parseErr)
			require.Len(t, parsed.Nodes, len(ed.Controls))
			_, parseErr = table.ParsePDF(ed.ParserID, parse.PDFInputs{Layout: []string{string(raw)}}, "0000000000000000000000000000000000000000000000000000000000000000", &expected)
			require.Error(t, parseErr)
		} else {
			oscalCount++
			parsed, parseErr := table.ParseCatalog(ed.ParserID, raw, ed.Code, ed.Version, &expected)
			require.NoError(t, parseErr)
			require.Len(t, parsed.Nodes, len(ed.Controls))
		}
	}
	require.Equal(t, 18, cisCount)
	require.Equal(t, 3, oscalCount)

	forged := append([]GrowthEdition(nil), base.Editions...)
	forged[3].ParserID = "cisbenchgcpfoundation-v5-0-1-pdf"
	_, _, err = GrowthParserTable(forged)
	require.Error(t, err)

	_, _, err = stageGrowthWorkspace(t.TempDir(), "20990101", base.Editions, files, fixture.CalibrationCases, table)
	require.NoError(t, err)
}

func TestGrowthStaging_RejectsPlantedSymlinks(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	base, ok := fixture.Prefix("base")
	require.True(t, ok)
	table, files, err := GrowthParserTable(base.Editions)
	require.NoError(t, err)

	t.Run("planted titles symlink", func(t *testing.T) {
		root := t.TempDir()
		victim := filepath.Join(t.TempDir(), "victim.csv")
		require.NoError(t, os.WriteFile(victim, []byte("keep"), 0600))
		require.NoError(t, os.MkdirAll(filepath.Join(root, "source", "trachuan"), 0700))
		require.NoError(t, os.Symlink(victim, filepath.Join(root, "source", "trachuan", "titles.csv")))
		_, _, stageErr := stageGrowthWorkspace(root, "20990101", base.Editions, files, fixture.CalibrationCases, table)
		require.Error(t, stageErr)
		got, readErr := os.ReadFile(victim)
		require.NoError(t, readErr)
		require.Equal(t, "keep", string(got))
	})

	t.Run("planted source directory symlink", func(t *testing.T) {
		root := t.TempDir()
		victimDir := t.TempDir()
		require.NoError(t, os.Symlink(victimDir, filepath.Join(root, "source")))
		_, _, stageErr := stageGrowthWorkspace(root, "20990101", base.Editions, files, fixture.CalibrationCases, table)
		require.Error(t, stageErr)
		entries, readErr := os.ReadDir(victimDir)
		require.NoError(t, readErr)
		require.Empty(t, entries)
	})

	t.Run("planted root symlink", func(t *testing.T) {
		victimDir := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(victimDir, link))
		_, _, stageErr := stageGrowthWorkspace(link, "20990101", base.Editions, files, fixture.CalibrationCases, table)
		require.Error(t, stageErr)
		entries, readErr := os.ReadDir(victimDir)
		require.NoError(t, readErr)
		require.Empty(t, entries)
	})
}
