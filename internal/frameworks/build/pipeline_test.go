package build

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"gopkg.in/yaml.v3"
)

func editRegistry(t *testing.T, edit func(*registry.Registry)) {
	t.Helper()
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	reg, err := registry.ParseWithTable(bytes.NewReader(data), parse.Default())
	require.NoError(t, err)
	edit(reg)
	data, err = yaml.Marshal(reg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", data, 0600))
}

func TestRun_CanonicalControlAndChunkOrder(t *testing.T) {
	work := fixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan/titles.csv"), []byte("code,version,citation,title\nfw-alpha,v10,A-2,Our title\n"), 0600))
	editRegistry(t, func(reg *registry.Registry) {
		reg.Frameworks[0].Version = "v10"
		reg.Frameworks[0].Ordinal = 2
		reg.Frameworks[1].Code = "fw-alpha"
		reg.Frameworks[1].Version = "v2"
	})
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	controls := readRows[Control](t, filepath.Join(base, "parse/controls.jsonl"))
	require.Len(t, controls, 6)
	require.Equal(t, "v2", controls[0].Version)
	require.Equal(t, "v10", controls[3].Version)
	for _, start := range []int{0, 3} {
		require.Equal(t, []string{"A", "A-2", "A-2(1)"}, []string{controls[start].CitationNorm, controls[start+1].CitationNorm, controls[start+2].CitationNorm})
	}
	chunks := readRows[Chunk](t, filepath.Join(base, "chunk/chunks.jsonl"))
	keys := make([]string, len(chunks))
	for i, chunk := range chunks {
		keys[i] = chunk.DocumentKey
	}
	require.True(t, sort.StringsAreSorted(keys))
}

func TestRun_WorkbookDroppedCount(t *testing.T) {
	work := fixture(t)
	source := os.Getenv("FRAMEWORKS_SOURCE_DIR")
	nistData := []byte(`{"catalog":{"groups":[{"id":"ac","title":"Access","controls":[{"id":"ac-1","title":"Policy","parts":[{"prose":"policy text"}]}]}]}}`)
	require.NoError(t, os.WriteFile(filepath.Join(source, "nist.json"), nistData, 0600))
	f := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, f.Close()) })
	require.NoError(t, f.SetSheetRow("Sheet1", "A1", &[]string{"Focal Document Element", "Reference Document Element", "Comments (Optional)"}))
	require.NoError(t, f.SetSheetRow("Sheet1", "A2", &[]string{"unrecognized control 1", "another control", "invented parser reject"}))
	require.NoError(t, f.SetSheetRow("Sheet1", "A3", &[]string{"unrecognized control 2", "another control", "invented parser reject"}))
	require.NoError(t, f.SetSheetRow("Sheet1", "A4", &[]string{"unrecognized control 3", "another control", "invented parser reject"}))
	require.NoError(t, f.SetSheetRow("Sheet1", "A5", &[]string{"AC-1", "5.2", "invented mapping text"}))
	buffer, err := f.WriteToBuffer()
	require.NoError(t, err)
	data := buffer.Bytes()
	require.NoError(t, os.WriteFile(filepath.Join(source, "mapping.xlsx"), data, 0600))
	editRegistry(t, func(reg *registry.Registry) {
		count := 2
		reg.Frameworks = []registry.Framework{{
			Code: "nist80053", Version: "r5", Name: "NIST 800-53", Publisher: "Invented",
			Language: "en", Access: "free", LicenceKind: "public-domain", LicenceURL: "https://example.invalid/license",
			Ordinal: 1, CitationScheme: "oscal-catalog", Parser: "nist-oscal-800-53", ExpectedControls: &count,
			Files: []registry.File{
				{Path: "nist.json", SHA256: digest(nistData), Size: int64(len(nistData)), Role: "catalog", Format: "oscal-json"},
				{Path: "mapping.xlsx", SHA256: digest(data), Size: int64(len(data)), Role: "mapping workbook", Format: "xlsx", Parser: "nist-olir"},
			},
		}}
	})
	require.NoError(t, os.Remove(filepath.Join(source, "trachuan/titles.csv")))
	var out bytes.Buffer
	require.NoError(t, testRun(context.Background(), "20990101", &out))
	for _, secret := range []string{"invented parser reject", "invented mapping text"} {
		require.NotContains(t, out.String(), secret)
	}
	gapsRaw, err := os.ReadFile(filepath.Join(work, "20990101/relate/gaps.jsonl"))
	require.NoError(t, err)
	for _, secret := range []string{"invented parser reject", "invented mapping text"} {
		require.NotContains(t, string(gapsRaw), secret)
	}
	gaps := readRows[Gap](t, filepath.Join(work, "20990101/relate/gaps.jsonl"))
	require.Equal(t, []Gap{{Kind: "mapping_dropped", Code: "nist80053", Version: "r5", Count: 1}}, gaps)
}

func TestRun_LicensedTextDoesNotChangePublicChunks(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	path := filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "fw-alpha.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	data = bytes.ReplaceAll(data, []byte("private body"), []byte("different licensed body"))
	data = bytes.ReplaceAll(data, []byte("publisher private title"), []byte("changed publisher title"))
	require.NoError(t, os.WriteFile(path, data, 0600))
	editRegistry(t, func(reg *registry.Registry) {
		reg.Frameworks[0].Files[0].SHA256 = digest(data)
		reg.Frameworks[0].Files[0].Size = int64(len(data))
	})
	require.NoError(t, testRun(context.Background(), "20990102", &bytes.Buffer{}))
	public := func(rel string) []Chunk {
		var rows []Chunk
		for _, chunk := range readRows[Chunk](t, filepath.Join(work, rel, "chunk/chunks.jsonl")) {
			if chunk.Index == "public" {
				rows = append(rows, chunk)
			}
		}
		return rows
	}
	require.Equal(t, public("20990101"), public("20990102"))
}

func TestRun_ChunksFollowControlOrdinals(t *testing.T) {
	work := fixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan/titles.csv"), []byte("code,version,citation,title\nfw-alpha,v1,Z-2,Our title\n"), 0600))
	path := filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "fw-alpha.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	data = bytes.Replace(data, []byte(`"id":"a-2","title"`), []byte(`"id":"a-2","props":[{"name":"label","value":"Z-2"}],"title"`), 1)
	require.NoError(t, os.WriteFile(path, data, 0600))
	editRegistry(t, func(reg *registry.Registry) {
		reg.Frameworks[0].Files[0].SHA256 = digest(data)
		reg.Frameworks[0].Files[0].Size = int64(len(data))
	})
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	rows := readRows[Chunk](t, filepath.Join(work, "20990101/chunk/chunks.jsonl"))
	var citations []string
	for _, row := range rows {
		if row.DocumentKey == "fwp:fw-alpha:v1" {
			citations = append(citations, row.Citation)
		}
	}
	require.Equal(t, []string{"A", "Z-2", "A-2(1)"}, citations)
}

func TestRun_SnapshotsReleaseVersionsOnly(t *testing.T) {
	work := fixture(t)
	editRegistry(t, func(reg *registry.Registry) { reg.Frameworks[1].Parser = "" })
	require.NoError(t, os.Remove(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "fw-beta.json")))
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	require.NoFileExists(t, filepath.Join(work, "20990101/snapshot/files/fw-beta.json"))
	rows := readRows[Control](t, filepath.Join(work, "20990101/parse/controls.jsonl"))
	require.Len(t, rows, 3)
}

func TestValidateLineage_InvalidParents(t *testing.T) {
	for _, parents := range [][]int{{0}, {-2}, {1}, {1, 0}} {
		nodes := make([]parse.Node, len(parents))
		for i, parent := range parents {
			nodes[i] = parse.Node{Parent: parent, Ordinal: i}
		}
		require.Error(t, validateLineage(nodes))
	}
}

func TestRun_RejectsMissingAmendedVersion(t *testing.T) {
	fixture(t)
	editRegistry(t, func(reg *registry.Registry) {
		date := "2024-01-01"
		reg.Frameworks[0].Released = &date
		reg.Frameworks[0].Amends = "missing"
	})
	err := testRun(context.Background(), "20990101", &bytes.Buffer{})
	require.EqualError(t, err, "parse: amended version missing")
}

func TestOrderedVersions_Amendments(t *testing.T) {
	base := registry.Framework{Code: "alpha", Version: "1"}
	amendment := registry.Framework{Code: "alpha", Version: "2", Amends: "1"}
	ordered, err := orderedVersions([]registry.Framework{amendment, base})
	require.NoError(t, err)
	require.Equal(t, []registry.Framework{base, amendment}, ordered)
	for _, versions := range [][]registry.Framework{
		{{Code: "alpha", Version: "1", Amends: "1"}},
		{{Code: "alpha", Version: "1", Amends: "2"}, {Code: "alpha", Version: "2", Amends: "1"}},
		{{Code: "alpha", Version: "2", Amends: "1"}, {Code: "beta", Version: "1"}},
	} {
		_, err := orderedVersions(versions)
		require.Error(t, err)
	}
}

func TestValidateAmendments_Controls(t *testing.T) {
	versions := []registry.Framework{{Code: "alpha", Version: "1"}, {Code: "alpha", Version: "2", Amends: "1"}}
	target := "4.1"
	controls := []Control{{Code: "alpha", Version: "1", Citation: target, Kind: "clause"}, {Code: "alpha", Version: "2", Citation: target, Kind: "amendment", Amends: &target}}
	require.NoError(t, validateAmendments(versions, controls, parse.Default()))
	for _, edit := range []func([]Control){
		func(c []Control) { c[1].Amends = nil },
		func(c []Control) { wrong := "4.2"; c[1].Amends = &wrong },
		func(c []Control) { c[0].Kind = "control" },
		func(c []Control) { c[1].Supersedes = &target },
	} {
		cloned := append([]Control(nil), controls...)
		edit(cloned)
		require.Error(t, validateAmendments(versions, cloned, parse.Default()))
	}
}

func TestReleaseVersions_AmendmentFollowsBase(t *testing.T) {
	earlier, later := "2020-01-01", "2022-01-01"
	reg := &registry.Registry{Frameworks: []registry.Framework{
		{Code: "alpha", Version: "1", Released: &later, Parser: "base"},
		{Code: "alpha", Version: "2", Amends: "1", Released: &earlier, Parser: "amendment"},
	}}
	got := releaseVersions(reg)
	require.Equal(t, "1", got[0].Version)
	require.Equal(t, "2", got[1].Version)
}

func TestValidateAmendments_RejectsRedirectedParser(t *testing.T) {
	versions := []registry.Framework{
		{Code: "iso27001", Version: "2013"},
		{Code: "iso27001", Version: "2022"},
		{Code: "iso27001", Version: "2022-amd1-2024", Parser: "iso27001-2022-amd1-pdf", Amends: "2013"},
	}
	citation := "X"
	controls := []Control{
		{Code: "iso27001", Version: "2013", Citation: citation, Kind: "clause"},
		{Code: "iso27001", Version: "2022", Citation: citation, Kind: "clause"},
		{Code: "iso27001", Version: "2022-amd1-2024", Citation: citation, Kind: "amendment", Amends: &citation},
	}
	require.ErrorContains(t, validateAmendments(versions, controls, parse.Default()), "amendment parser target mismatch")
}

func TestValidateAmendments_UsesSelectedParserTable(t *testing.T) {
	entry := parse.Default()["iso27001-2022-amd1-pdf"]
	entry.EditionCode, entry.EditionVersion = "alpha", "2"
	entry.AmendsCode, entry.AmendsVersion = "alpha", "1"
	table := parse.Table{"invented-amendment": entry}
	versions := []registry.Framework{{Code: "alpha", Version: "1"}, {Code: "alpha", Version: "2", Parser: "invented-amendment", Amends: "1"}}
	citation := "X"
	controls := []Control{{Code: "alpha", Version: "1", Citation: citation, Kind: "clause"}, {Code: "alpha", Version: "2", Citation: citation, Kind: "amendment", Amends: &citation}}
	require.NoError(t, validateAmendments(versions, controls, table))
	entry.AmendsVersion = "other"
	table["invented-amendment"] = entry
	require.ErrorContains(t, validateAmendments(versions, controls, table), "amendment parser target mismatch")
}

func TestValidateAmendments_RejectsInvalidParserDeclaration(t *testing.T) {
	entry := parse.Default()["iso27001-2022-amd1-pdf"]
	entry.AmendsVersion = ""
	table := parse.Table{"invented-amendment": entry}
	versions := []registry.Framework{{Code: "alpha", Version: "1"}, {Code: "alpha", Version: "2", Parser: "invented-amendment", Amends: "1"}}
	citation := "X"
	controls := []Control{{Code: "alpha", Version: "1", Citation: citation, Kind: "clause"}, {Code: "alpha", Version: "2", Citation: citation, Kind: "amendment", Amends: &citation}}
	require.Error(t, validateAmendments(versions, controls, table))
}

func TestValidateAmendments_RejectsRelabeledEdition(t *testing.T) {
	versions := []registry.Framework{{Code: "iso27001", Version: "2022"}, {Code: "iso27001", Version: "wrong-label", Parser: "iso27001-2022-amd1-pdf", Amends: "2022"}}
	citation := "X"
	controls := []Control{{Code: "iso27001", Version: "2022", Citation: citation, Kind: "clause"}, {Code: "iso27001", Version: "wrong-label", Citation: citation, Kind: "amendment", Amends: &citation}}
	require.Error(t, validateAmendments(versions, controls, parse.Default()))
}
