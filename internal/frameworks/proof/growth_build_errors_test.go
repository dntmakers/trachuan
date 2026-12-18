//go:build frameworksproof

package proof

import (
	"crypto/sha256"
	"danny.vn/trachuan/internal/frameworks/parse"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

const buildMarker = "PRIVATE_MARKER"

func markerEdition(id, scheme string, controls ...GrowthControl) GrowthEdition {
	return GrowthEdition{ID: id, Code: "cisbenchinvented", Version: "v1", CitationScheme: scheme, ParserID: "invented-parser", ParserRevision: "1", Controls: controls}
}

func requireNoMarker(t *testing.T, err error, secrets ...string) {
	t.Helper()
	require.Error(t, err)
	for _, secret := range append(secrets, buildMarker) {
		require.NotContains(t, strings.ToLower(err.Error()), strings.ToLower(secret))
	}
}

func TestGrowthBuildPath_ParserErrorsNeverEchoInputValues(t *testing.T) {
	section := GrowthControl{Citation: "1", Kind: "section"}
	cases := []struct {
		name     string
		editions []GrowthEdition
		secrets  []string
	}{
		{"duplicate source file", []GrowthEdition{markerEdition(buildMarker, "oscal-catalog"), markerEdition(buildMarker, "oscal-catalog")}, nil},
		{"unsupported scheme", []GrowthEdition{markerEdition("a", buildMarker)}, nil},
		{"default parser override", func() []GrowthEdition {
			ed := markerEdition("a", "cis-benchmark", section)
			ed.ParserID = "cisbenchgcpfoundation-v5-0-1-pdf"
			return []GrowthEdition{ed}
		}(), []string{"cisbenchgcpfoundation-v5-0-1-pdf"}},
		{"duplicate custom parser", func() []GrowthEdition {
			first, second := markerEdition("a", "cis-benchmark", section), markerEdition("b", "cis-benchmark", section)
			first.ParserID, second.ParserID = buildMarker, buildMarker
			return []GrowthEdition{first, second}
		}(), nil},
		{"missing oscal family", []GrowthEdition{markerEdition("a", "oscal-catalog", GrowthControl{Citation: buildMarker + "-1", Kind: "control", Parent: buildMarker})}, nil},
		{"missing oscal control", []GrowthEdition{markerEdition("a", "oscal-catalog", GrowthControl{Citation: buildMarker + "-1", Kind: "enhancement", Parent: buildMarker})}, nil},
		{"unsupported oscal kind", []GrowthEdition{markerEdition("a", "oscal-catalog", GrowthControl{Citation: "A", Kind: buildMarker})}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := GrowthParserTable(tc.editions)
			requireNoMarker(t, err, tc.secrets...)
		})
	}
}

func TestGrowthBuildPath_CISParserErrorsNeverEchoInputValues(t *testing.T) {
	ed := markerEdition("a", "cis-benchmark", GrowthControl{Citation: "1", Kind: "section", Status: "active"})
	table, files, err := GrowthParserTable([]GrowthEdition{ed})
	require.NoError(t, err)
	raw := files["a.pdf"]
	entry := table["invented-parser"]
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	for name, payload := range map[string]growthCISPayload{
		"unknown parent":   {Controls: []growthCISNodeInput{{Citation: "1", Kind: "section", Parent: buildMarker}}},
		"invalid citation": {Controls: []growthCISNodeInput{{Citation: buildMarker, Kind: "section"}}},
	} {
		t.Run(name, func(t *testing.T) {
			encoded, marshalErr := json.Marshal(payload)
			require.NoError(t, marshalErr)
			_, parseErr := entry.Parse(parsePDFInputs(string(encoded)), sum, nil)
			requireNoMarker(t, parseErr)
		})
	}
}

func TestGrowthBuildPath_EmbedderErrorsNeverEchoInputValues(t *testing.T) {
	valid := []VectorWeight{{Dim: 0, Weight: 1}}
	bad := []VectorWeight{{Dim: -1, Weight: 1}}
	synthetic := func(editions []GrowthEdition, calibration []GrowthCalibrationCase, probes []GrowthProbe) GrowthFixture {
		return GrowthFixture{Embedder: GrowthEmbedderSynthetic, Editions: editions, CalibrationCases: calibration, Probes: probes}
	}
	cases := map[string]GrowthFixture{
		"control vector":     synthetic([]GrowthEdition{markerEdition(buildMarker, "oscal-catalog", GrowthControl{Citation: buildMarker, Vector: bad})}, nil, nil),
		"calibration vector": synthetic(nil, []GrowthCalibrationCase{{ID: buildMarker, Question: "q", Vector: bad}}, nil),
		"probe vector":       synthetic(nil, nil, []GrowthProbe{{ID: buildMarker, Question: "q", Vector: bad}}),
		"conflicting query": synthetic(nil, nil, []GrowthProbe{
			{ID: "first", Question: "q", Vector: valid},
			{ID: buildMarker, Question: "q", Vector: []VectorWeight{{Dim: 1, Weight: 1}}},
		}),
	}
	for name, fixture := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := NewGrowthEmbedders(fixture)
			requireNoMarker(t, err)
		})
	}
	embedded, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	doc, _, err := NewGrowthEmbedders(embedded)
	require.NoError(t, err)
	t.Run("undeclared chunk", func(t *testing.T) {
		_, buildErr := doc.Build(t.Context(), "fw:"+buildMarker+":"+buildMarker, []build.Chunk{{Citation: buildMarker}}, "hash")
		requireNoMarker(t, buildErr)
	})
	t.Run("invalid document key", func(t *testing.T) {
		_, buildErr := doc.Build(t.Context(), buildMarker, nil, "hash")
		requireNoMarker(t, buildErr)
	})
}

func TestGrowthBuildPath_FileStagingErrorsNeverEchoInputValues(t *testing.T) {
	root := t.TempDir()
	opened, err := openGrowthTestRoot(root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })
	require.NoError(t, writeExclusiveNoFollow(opened, buildMarker+".json", []byte("{}")))
	requireNoMarker(t, writeExclusiveNoFollow(opened, buildMarker+".json", []byte("{}")), root)
}

func parsePDFInputs(layout string) parse.PDFInputs { return parse.PDFInputs{Layout: []string{layout}} }

func openGrowthTestRoot(dir string) (*os.Root, error) { return os.OpenRoot(dir) }

func TestGrowthBuildPath_ForeignCausesNeverEchoInputValues(t *testing.T) {
	t.Run("registry refuses alias", func(t *testing.T) {
		editions := []GrowthEdition{{
			ID: "a", Code: "fw-a", Version: "1", Name: "Invented", Publisher: "Invented", Language: "en", Access: "free",
			LicenseKind: "public-domain", LicenseURL: "https://example.invalid/license", Released: "2099-01-01", Ordinal: 1,
			Aliases: []string{buildMarker, buildMarker}, CitationScheme: "oscal-catalog", ParserID: "nist-oscal-800-53", ParserRevision: "1",
			Controls: []GrowthControl{
				{Citation: "A", Kind: "family", PublisherTitle: "Family", Title: "Family", Status: "active"},
				{Citation: "A-1", Kind: "control", Parent: "A", PublisherTitle: "Control", Title: "Control", Status: "active"},
			},
		}}
		table, files, err := GrowthParserTable(editions)
		require.NoError(t, err)
		_, _, err = stageGrowthWorkspace(t.TempDir(), "20990101", editions, files, nil, table)
		requireNoMarker(t, err)
		var wrapped *growthError
		require.ErrorAs(t, err, &wrapped)
		require.Contains(t, wrapped.Unwrap().Error(), buildMarker)
	})
	t.Run("work directory path", func(t *testing.T) {
		_, err := createPrivateGrowthWorkspace(filepath.Join(t.TempDir(), buildMarker))
		requireNoMarker(t, err)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}
