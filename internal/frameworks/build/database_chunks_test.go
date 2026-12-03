package build

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/stretchr/testify/require"
)

func evidenceFixture() (databaseInputs, databaseIDs, relate.TypedEdge) {
	d := databaseInputs{versions: []registry.Framework{{Code: "fw-alpha", Version: "v1", Access: "licensed"}, {Code: "fw-beta", Version: "v1", Access: "licensed"}}}
	ids := databaseIDs{versions: map[string]int64{"fw-alpha:v1": 2, "fw-beta:v1": 1}}
	edge := relate.TypedEdgeFromEdge(relate.Edge{From: relate.Key{Code: "fw-alpha", Version: "v1", Citation: "A.1"}, To: relate.Key{Code: "fw-beta", Version: "v1", Citation: "B.1"}, Evidence: &relate.Evidence{Value: "Invented", Requires: []string{"fw:fw-alpha:v1", "fw:fw-beta:v1"}}})
	return d, ids, edge
}

func TestEvidenceDependencies_RejectsUnloadedVersions(t *testing.T) {
	for _, access := range []string{"free", "licensed"} {
		for end, name := range []string{"from", "to"} {
			t.Run(access+"/"+name, func(t *testing.T) {
				d, ids, edge := evidenceFixture()
				d.versions[end].Access = access
				if access == "free" {
					edge.Evidence.Requires = []string{"fw:fw-beta:v1"}
					if end == 1 {
						edge.Evidence.Requires = []string{"fw:fw-alpha:v1"}
					}
				}
				delete(ids.versions, versionKey(d.versions[end].Code, d.versions[end].Version))
				_, err := evidenceDependencies(d, ids, edge)
				require.Error(t, err)
			})
		}
	}
}

func TestLexicalPostings_UsesLawNormalizationAndTermFrequency(t *testing.T) {
	rows, count, err := lexicalPostings("ĐIỆN điện alpha", "Framework Alpha")
	require.NoError(t, err)
	require.Equal(t, 5, count)
	require.Equal(t, []posting{{"alpha", 2}, {"dien", 2}, {"framework", 1}}, rows)
	rows, count, err = lexicalPostings("...", "")
	require.NoError(t, err)
	require.Zero(t, count)
	require.Empty(t, rows)
}

func TestEvidenceDependencies_FailsClosed(t *testing.T) {
	d, ids, edge := evidenceFixture()
	deps, err := evidenceDependencies(d, ids, edge)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, deps)
	for _, requires := range [][]string{nil, {}, {"fw:fw-alpha:v1"}, {"fw:fw-beta:v1", "fw:fw-alpha:v1"}, {"fw:fw-alpha:v1", "fw:fw-beta:v1", "fw:unknown:v1"}} {
		edge.Evidence.Requires = requires
		_, err = evidenceDependencies(d, ids, edge)
		require.Error(t, err)
	}
	d.versions[0].Access = "free"
	d.versions[1].Access = "free"
	edge.Evidence.Requires = []string{}
	deps, err = evidenceDependencies(d, ids, edge)
	require.NoError(t, err)
	require.Empty(t, deps)
	d.versions[0].Access = ""
	_, err = evidenceDependencies(d, ids, edge)
	require.ErrorContains(t, err, "unknown evidence access")
	d.versions[0].Access = "free"
	d.versions = d.versions[:1]
	_, err = evidenceDependencies(d, ids, edge)
	require.ErrorContains(t, err, "evidence version not in release")
}

func TestEvidenceDependencies_TypedSourcesAndAdditionalLicensedVersion(t *testing.T) {
	olirFile := registry.File{Path: "olir.xlsx", Role: "mapping workbook", Format: "xlsx", Parser: "nist-olir"}
	d := databaseInputs{
		versions: []registry.Framework{
			{Code: "fw-alpha", Version: "v1", Access: "free", Parser: "nist-oscal-800-53"},
			{Code: "fw-beta", Version: "v1", Access: "free"},
			{Code: "fw-gamma", Version: "v1", Access: "licensed", Files: []registry.File{olirFile}},
		},
	}
	ids := databaseIDs{versions: map[string]int64{"fw-alpha:v1": 1, "fw-beta:v1": 2, "fw-gamma:v1": 3}}

	olirTo := relate.Key{Code: "fw-beta", Version: "v1", Citation: "B.1"}
	olirEdge := relate.TypedEdge{
		Kind:      "cross_version",
		From:      relate.Key{Code: "fw-alpha", Version: "v1", Citation: "A.1"},
		Control:   &olirTo,
		Relation:  "related",
		Source:    "nist-olir",
		Resolved:  true,
		Admission: "direct",
		Evidence:  &relate.TypedEvidence{Value: "Workbook note", Requires: []string{"fw:fw-gamma:v1"}, HasTextSource: true},
	}
	deps, err := evidenceDependencies(d, ids, olirEdge)
	require.NoError(t, err)
	require.Equal(t, []int64{3}, deps)

	missingSourceDep := olirEdge
	missingSourceDep.Evidence = &relate.TypedEvidence{Value: "Workbook note", Requires: []string{}, HasTextSource: true}
	_, err = evidenceDependencies(d, ids, missingSourceDep)
	require.ErrorContains(t, err, "evidence dependency mismatch")

	reviewedKeyEdge := olirEdge
	reviewedKeyEdge.Admission = "reviewed_key"
	_, err = evidenceDependencies(d, ids, reviewedKeyEdge)
	require.ErrorContains(t, err, "reviewed_key edge must not carry evidence")

	unknownSourceEdge := olirEdge
	unknownSourceEdge.Source = "unknown-source"
	_, err = evidenceDependencies(d, ids, unknownSourceEdge)
	require.ErrorContains(t, err, "unknown evidence source dependencies")

	lawTarget := relate.LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5"}
	lawEdge := relate.TypedEdge{
		Kind:      "control_law",
		From:      relate.Key{Code: "fw-alpha", Version: "v1", Citation: "A.1"},
		Law:       &lawTarget,
		Relation:  "related",
		Source:    "reviewed-knowledge",
		Resolved:  true,
		Admission: "reviewed_law",
		Evidence:  &relate.TypedEvidence{Value: "Verified law quote.", Requires: []string{}, HasTextSource: true},
	}
	deps, err = evidenceDependencies(d, ids, lawEdge)
	require.NoError(t, err)
	require.Empty(t, deps)

	lawNonEmpty := lawEdge
	lawNonEmpty.Evidence = &relate.TypedEvidence{Value: "Verified law quote.", Requires: []string{"fw:fw-gamma:v1"}, HasTextSource: true}
	_, err = evidenceDependencies(d, ids, lawNonEmpty)
	require.ErrorContains(t, err, "evidence dependency mismatch")

	ocr := "ocr"
	lawOCR := lawEdge
	lawOCR.Evidence = &relate.TypedEvidence{Value: "Verified law quote.", Requires: []string{}, TextSource: &ocr, HasTextSource: true}
	_, err = evidenceDependencies(d, ids, lawOCR)
	require.ErrorContains(t, err, "control_law evidence text_source must be null")
}
