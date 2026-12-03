package build

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/stretchr/testify/require"
)

func TestEvaluateRecipe_VersionTwo(t *testing.T) {
	r := stepRecipe("evaluate")
	require.Equal(t, "evaluate", r.Name)
	require.Equal(t, 2, r.Version)
	require.Equal(t, 1, r.Parameters["restored_edges"])
	require.Equal(t, 1, r.Parameters["downstream"])
}

func TestCompareRestoredEdges_PassAndRefusals(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	i64Ptr := func(n int64) *int64 { return &n }

	secretQuote := "SECRET_VERIFIED_LAW_QUOTE_88"
	secretNote := "SECRET_LICENSED_NOTE_99"
	mutatedNote := "MUTATED_SECRET_NOTE_77"
	unexpectedNote := "UNEXPECTED_SECRET_NOTE_66"
	ocrSource := "ocr"

	wantVersions := []registry.Framework{
		{Code: "ciscontrols", Version: "v8.1", Access: "licensed", Parser: "nist-oscal-800-53"},
		{Code: "iso27001", Version: "2022", Access: "licensed", Parser: "nist-oscal-800-53"},
		{
			Code: "nist80053", Version: "r5", Access: "free", Parser: "nist-oscal-800-53",
			Files: []registry.File{{Role: "mapping workbook", Parser: "nist-olir"}},
		},
	}
	wantControls := []Control{
		{Code: "ciscontrols", Version: "v8.1", Citation: "CIS-1"},
		{Code: "iso27001", Version: "2022", Citation: "A.5.2"},
		{Code: "nist80053", Version: "r5", Citation: "AC-1"},
		{Code: "nist80053", Version: "r5", Citation: "AC-2"},
	}
	versionsByID := map[int64]restoredVersion{
		1: {id: 1, code: "ciscontrols", version: "v8.1", access: "licensed"},
		2: {id: 2, code: "iso27001", version: "2022", access: "licensed"},
		3: {id: 3, code: "nist80053", version: "r5", access: "free"},
	}

	wantEdges := []relate.TypedEdge{
		{
			Kind:      "cross_version",
			From:      relate.Key{Code: "ciscontrols", Version: "v8.1", Citation: "CIS-1"},
			Control:   &relate.Key{Code: "iso27001", Version: "2022", Citation: "A.5.2"},
			Relation:  "equivalent",
			Source:    "cis-v8.1-mappings",
			Resolved:  true,
			Admission: "reviewed_key",
		},
		{
			Kind:      "cross_version",
			From:      relate.Key{Code: "ciscontrols", Version: "v8.1", Citation: "CIS-1"},
			Control:   &relate.Key{Code: "iso27001", Version: "2022", Citation: "A.5.2"},
			Relation:  "related",
			Source:    "nist-olir",
			Resolved:  true,
			Admission: "direct",
			Evidence:  &relate.TypedEvidence{Value: secretNote, Requires: []string{"fw:ciscontrols:v8.1", "fw:iso27001:2022"}, TextSource: &ocrSource},
		},
		{
			Kind:      "control_law",
			From:      relate.Key{Code: "ciscontrols", Version: "v8.1", Citation: "CIS-1"},
			Law:       &relate.LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5"},
			Relation:  "related",
			Source:    "reviewed-knowledge",
			Resolved:  true,
			Admission: "reviewed_law",
			Evidence:  &relate.TypedEvidence{Value: secretQuote, Requires: []string{}, TextSource: nil},
		},
		{
			Kind:      "within_version",
			From:      relate.Key{Code: "nist80053", Version: "r5", Citation: "AC-1"},
			Control:   &relate.Key{Code: "nist80053", Version: "r5", Citation: "AC-2"},
			Relation:  "moved-to",
			Source:    "nist-oscal",
			Resolved:  true,
			Admission: "direct",
		},
		{
			Kind:      "within_version",
			From:      relate.Key{Code: "nist80053", Version: "r5", Citation: "AC-1"},
			Control:   &relate.Key{Code: "nist80053", Version: "r5", Citation: "AC-9"},
			Relation:  "related",
			Source:    "nist-oscal",
			Resolved:  false,
			Admission: "direct",
		},
	}
	wantLaw := []lawRelease{{Country: "vn", Rel: "20990101"}}

	baseState := func() ([]restoredMappingRow, []restoredEvidenceRow, []restoredLawBasis) {
		mappings := []restoredMappingRow{
			{
				id: 1, kind: "cross_version",
				fromCode: "ciscontrols", fromVersion: "v8.1", fromCitation: "CIS-1",
				toCode: strPtr("iso27001"), toVersion: strPtr("2022"), toCitation: strPtr("A.5.2"),
				relation: "equivalent", source: "cis-v8.1-mappings",
				fromVersionID: i64Ptr(1), toVersionID: i64Ptr(2), resolved: true,
			},
			{
				id: 2, kind: "cross_version",
				fromCode: "ciscontrols", fromVersion: "v8.1", fromCitation: "CIS-1",
				toCode: strPtr("iso27001"), toVersion: strPtr("2022"), toCitation: strPtr("A.5.2"),
				relation: "related", source: "nist-olir",
				fromVersionID: i64Ptr(1), toVersionID: i64Ptr(2), resolved: true,
			},
			{
				id: 3, kind: "control_law",
				fromCode: "ciscontrols", fromVersion: "v8.1", fromCitation: "CIS-1",
				lawCountry: strPtr("vn"), lawDocumentKey: strPtr("vn:vbpl:1"), lawAnchor: strPtr("dieu-5"),
				relation: "related", source: "reviewed-knowledge",
				fromVersionID: i64Ptr(1), resolved: true,
			},
			{
				id: 4, kind: "within_version",
				fromCode: "nist80053", fromVersion: "r5", fromCitation: "AC-1",
				toCode: strPtr("nist80053"), toVersion: strPtr("r5"), toCitation: strPtr("AC-2"),
				relation: "moved-to", source: "nist-oscal",
				fromVersionID: i64Ptr(3), toVersionID: i64Ptr(3), resolved: true,
			},
			{
				id: 5, kind: "within_version",
				fromCode: "nist80053", fromVersion: "r5", fromCitation: "AC-1",
				toCode: strPtr("nist80053"), toVersion: strPtr("r5"), toCitation: strPtr("AC-9"),
				relation: "related", source: "nist-oscal",
				fromVersionID: i64Ptr(3), toVersionID: nil, resolved: false,
			},
		}
		evidence := []restoredEvidenceRow{
			{mappingID: 2, kind: "cross_version", evidence: secretNote, licensedVersionIDs: []int64{1, 2}, textSource: strPtr("ocr")},
			{mappingID: 3, kind: "control_law", evidence: secretQuote, licensedVersionIDs: []int64{}, textSource: nil},
		}
		basis := []restoredLawBasis{{country: "vn", rel: "20990101"}}
		return mappings, evidence, basis
	}

	m, e, b := baseState()
	res, err := compareRestoredEdges(wantEdges, wantLaw, wantVersions, wantControls, 6, m, e, b, versionsByID)
	require.NoError(t, err)
	require.Equal(t, RestoredEdgesResult{EdgeCount: 5, EvidenceCount: 2, LawBasisCount: 1, Pass: true}, res)

	cases := []struct {
		name          string
		extraLaw      []lawRelease
		omitWantLaw   bool
		dropVersionID int64
		mutate        func(*[]restoredMappingRow, *[]restoredEvidenceRow, *[]restoredLawBasis)
		wantErr       string
		forbidden     []string
	}{
		{
			name: "extra edge row",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*m = append(*m, restoredMappingRow{
					id: 6, kind: "within_version",
					fromCode: "nist80053", fromVersion: "r5", fromCitation: "AC-2",
					toCode: strPtr("nist80053"), toVersion: strPtr("r5"), toCitation: strPtr("AC-1"),
					relation: "related", source: "nist-oscal",
					fromVersionID: i64Ptr(3), toVersionID: i64Ptr(3), resolved: true,
				})
			},
			wantErr: "restored edges extra key",
		},
		{
			name: "missing edge row",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*m = (*m)[:4]
			},
			wantErr: "restored edges missing key",
		},
		{
			name: "duplicate id",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[4].id = 4
			},
			wantErr: "restored edges duplicate id",
		},
		{
			name: "duplicate key",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				dup := (*m)[3]
				dup.id = 99
				*m = append(*m, dup)
			},
			wantErr: "restored edges duplicate key",
		},
		{
			name: "out of order",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[3], (*m)[4] = (*m)[4], (*m)[3]
			},
			wantErr: "restored edges out of order",
		},
		{
			name: "endpoint mismatch on law edge",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[2].toCode = strPtr("iso27001")
			},
			wantErr:   "restored edge endpoint mismatch",
			forbidden: []string{"iso27001"},
		},
		{
			name: "endpoint mismatch on within_version edge with law_country",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[3].lawCountry = strPtr("zz")
			},
			wantErr:   "restored edge endpoint mismatch",
			forbidden: []string{"zz"},
		},
		{
			name: "changed kind",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[3].kind = "cross_version"
			},
			wantErr: "restored edge kind mismatch",
		},
		{
			name: "changed resolved",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[3].resolved = false
				(*m)[3].toVersionID = nil
			},
			wantErr: "restored edge resolved mismatch",
		},
		{
			name: "resolved edge wiped from_version_id",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[3].fromVersionID = nil
			},
			wantErr: "restored edge version reference mismatch",
		},
		{
			name: "resolved edge wrong to_version_id",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[3].toVersionID = i64Ptr(1)
			},
			wantErr: "restored edge version reference mismatch",
		},
		{
			name: "unresolved edge wiped from_version_id",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[4].fromVersionID = nil
			},
			wantErr: "restored edge version reference mismatch",
		},
		{
			name:          "missing restored version with wiped unresolved from_version_id",
			dropVersionID: 3,
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[4].fromVersionID = nil
			},
			wantErr:   "restored framework version missing",
			forbidden: []string{"nist80053", "r5"},
		},
		{
			name: "unresolved edge wrong to_version_id",
			mutate: func(m *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*m)[4].toVersionID = i64Ptr(3)
			},
			wantErr: "restored edge version reference mismatch",
		},
		{
			name: "changed evidence value",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[0].evidence = mutatedNote
			},
			wantErr:   "restored evidence value mismatch",
			forbidden: []string{mutatedNote},
		},
		{
			name: "changed evidence dependency set",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[0].licensedVersionIDs = []int64{2}
			},
			wantErr: "restored evidence dependency mismatch",
		},
		{
			name: "unsorted dependency ids",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[0].licensedVersionIDs = []int64{2, 1}
			},
			wantErr: "restored evidence dependencies not canonical",
		},
		{
			name: "duplicate dependency ids",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[0].licensedVersionIDs = []int64{1, 1}
			},
			wantErr: "restored evidence dependencies not canonical",
		},
		{
			name: "changed evidence text_source",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[0].textSource = strPtr("ocr_agent_corrected")
			},
			wantErr: "restored evidence text_source mismatch",
		},
		{
			name: "evidence kind mismatch",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[0].kind = "within_version"
			},
			wantErr: "restored evidence kind mismatch",
		},
		{
			name: "unexpected evidence row",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*e = append(*e, restoredEvidenceRow{mappingID: 4, kind: "within_version", evidence: unexpectedNote, licensedVersionIDs: []int64{}})
			},
			wantErr:   "restored evidence unexpected row",
			forbidden: []string{unexpectedNote},
		},
		{
			name: "missing evidence on non-law edge",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*e = (*e)[1:]
			},
			wantErr: "restored evidence missing row",
		},
		{
			name: "multiple evidence rows on non-law edge",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*e = append(*e, (*e)[0])
			},
			wantErr: "restored edge multiple evidence rows",
		},
		{
			name: "orphan evidence row",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*e = append(*e, restoredEvidenceRow{mappingID: 999, kind: "within_version", evidence: unexpectedNote, licensedVersionIDs: []int64{}})
			},
			wantErr:   "restored evidence orphan row",
			forbidden: []string{unexpectedNote},
		},
		{
			name: "missing evidence row on law edge",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*e = (*e)[:1]
			},
			wantErr: "restored control_law edge missing evidence",
		},
		{
			name: "second evidence row on law edge",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				*e = append(*e, restoredEvidenceRow{mappingID: 3, kind: "control_law", evidence: secretQuote, licensedVersionIDs: []int64{}})
			},
			wantErr: "restored control_law edge multiple evidence rows",
		},
		{
			name: "non-empty dependencies on law edge",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[1].licensedVersionIDs = []int64{1}
			},
			wantErr: "restored control_law evidence dependency mismatch",
		},
		{
			name: "non-null text_source on law edge",
			mutate: func(_ *[]restoredMappingRow, e *[]restoredEvidenceRow, _ *[]restoredLawBasis) {
				(*e)[1].textSource = strPtr("ocr")
			},
			wantErr: "restored control_law evidence text_source mismatch",
		},
		{
			name:     "unused country missing in mapping_law_basis",
			extraLaw: []lawRelease{{Country: "th", Rel: "20990103"}},
			mutate:   func(_ *[]restoredMappingRow, _ *[]restoredEvidenceRow, _ *[]restoredLawBasis) {},
			wantErr:  "restored mapping_law_basis missing row",
			forbidden: []string{
				"th", "20990103",
			},
		},
		{
			name:        "edge country missing in mapping_law_basis",
			omitWantLaw: true,
			mutate: func(_ *[]restoredMappingRow, _ *[]restoredEvidenceRow, b *[]restoredLawBasis) {
				*b = nil
			},
			wantErr:   "restored mapping_law_basis missing row",
			forbidden: []string{"vn", "20990101"},
		},
		{
			name: "wrong mapping_law_basis release",
			mutate: func(_ *[]restoredMappingRow, _ *[]restoredEvidenceRow, b *[]restoredLawBasis) {
				(*b)[0].rel = "20990102"
			},
			wantErr:   "restored mapping_law_basis release mismatch",
			forbidden: []string{"vn", "20990102", "20990101"},
		},
		{
			name: "extra mapping_law_basis row",
			mutate: func(_ *[]restoredMappingRow, _ *[]restoredEvidenceRow, b *[]restoredLawBasis) {
				*b = append(*b, restoredLawBasis{country: "th", rel: "20990102"})
			},
			wantErr:   "restored mapping_law_basis extra row",
			forbidden: []string{"th", "20990102"},
		},
		{
			name: "duplicate mapping_law_basis country",
			mutate: func(_ *[]restoredMappingRow, _ *[]restoredEvidenceRow, b *[]restoredLawBasis) {
				*b = append(*b, (*b)[0])
			},
			wantErr:   "restored mapping_law_basis duplicate country",
			forbidden: []string{"vn", "20990101"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mappings, evidence, basis := baseState()
			var law []lawRelease
			if !tc.omitWantLaw {
				law = append(law, wantLaw...)
			}
			law = append(law, tc.extraLaw...)
			versions := make(map[int64]restoredVersion, len(versionsByID))
			for id, v := range versionsByID {
				if id != tc.dropVersionID {
					versions[id] = v
				}
			}
			tc.mutate(&mappings, &evidence, &basis)
			_, checkErr := compareRestoredEdges(wantEdges, law, wantVersions, wantControls, 6, mappings, evidence, basis, versions)
			require.ErrorContains(t, checkErr, tc.wantErr)
			for _, secret := range append([]string{secretQuote, secretNote, "CIS-1", "vn:vbpl:1"}, tc.forbidden...) {
				require.NotContains(t, checkErr.Error(), secret)
			}
		})
	}

	t.Run("duplicate expected edge key", func(t *testing.T) {
		mappings, evidence, basis := baseState()
		dupWant := append([]relate.TypedEdge{}, wantEdges...)
		dupWant = append(dupWant, wantEdges[0])
		_, checkErr := compareRestoredEdges(dupWant, wantLaw, wantVersions, wantControls, 6, mappings, evidence, basis, versionsByID)
		require.ErrorContains(t, checkErr, "restored edges duplicate expected key")
		for _, secret := range []string{secretQuote, secretNote, "CIS-1", "A.5.2", "cis-v8.1-mappings", "vn:vbpl:1"} {
			require.NotContains(t, checkErr.Error(), secret)
		}
	})

	t.Run("count mismatch guard", func(t *testing.T) {
		checkErr := compareOrderedKeys([]string{"k"}, []string{"k", "k"}, keyCompareMessages{
			dupGot:   "restored edges duplicate key",
			extra:    "restored edges extra key",
			missing:  "restored edges missing key",
			count:    "restored edges count mismatch",
			order:    "restored edges out of order",
			asStatic: true,
		})
		require.ErrorContains(t, checkErr, "restored edges count mismatch")
	})
}
