package downstream_test

import (
	"bytes"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/stretchr/testify/require"
)

func strPtr(s string) *string { return &s }

func versionKeyPtr(code, version string) *downstream.VersionKey {
	return &downstream.VersionKey{Code: code, Version: version}
}

func controlKeyPtr(code, version, citation string) *downstream.ControlKey {
	return &downstream.ControlKey{Code: code, Version: version, Citation: citation}
}

func sampleIdentity() downstream.Identity {
	return downstream.Identity{
		Header: downstream.IdentityHeader{
			Version:  1,
			Rel:      "20990102",
			LawBasis: map[string]string{"vn": "20990101"},
		},
		Versions: []downstream.VersionRecord{
			{
				ID:          downstream.VersionKey{Code: "fw-beta", Version: "1.0"},
				Name:        "Invented Beta",
				Publisher:   "Invented Org",
				Language:    "en",
				Released:    nil,
				Ordinal:     1,
				Access:      downstream.AccessLicensed,
				LicenceKind: "proprietary",
				LicenceURL:  nil,
			},
			{
				ID:          downstream.VersionKey{Code: "fw-alpha", Version: "2.0"},
				Name:        "Invented Alpha",
				Publisher:   "Invented Org",
				Language:    "vi",
				Released:    strPtr("2099-01-01"),
				Ordinal:     2,
				Access:      downstream.AccessFree,
				LicenceKind: "cc-by-4.0",
				LicenceURL:  strPtr("https://example.invalid/cc-by4"),
				Supersedes:  versionKeyPtr("fw-alpha", "1.0"),
				Amends:      versionKeyPtr("fw-alpha", "1.5"),
			},
		},
		Controls: []downstream.ControlRecord{
			{
				ID:          downstream.ControlKey{Code: "fw-beta", Version: "1.0", Citation: "B-1"},
				ControlKind: "requirement",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "", Terms: downstream.TitleTermsPending},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A-1"},
				ControlKind: "control",
				Parent:      controlKeyPtr("fw-alpha", "2.0", "A"),
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Invented Title <1>", Terms: downstream.TitleTermsPending},
				Supersedes:  controlKeyPtr("fw-alpha", "1.0", "A-1"),
				Amends:      controlKeyPtr("fw-alpha", "1.5", "A-1"),
				Text: &downstream.ControlText{
					TitleOriginal: "Original \"A\"\t\\Tiêu đề",
					Body:          "Line 1\nLine 2 <&>",
					Notes:         []string{"Note 1"},
					Tables:        []string{},
				},
			},
		},
		Edges: []downstream.EdgeRecord{
			{
				EdgeKind: downstream.EdgeControlLaw,
				From:     downstream.ControlKey{Code: "fw-beta", Version: "1.0", Citation: "B-1"},
				To:       downstream.EdgeTarget{Law: &downstream.LawKey{Country: "vn", Key: "vn:invented-doc", Anchor: "dieu-1/khoan-2"}},
				Relation: "related",
				Source:   downstream.SourceReviewedKnowledge,
				Resolved: true,
				Evidence: strPtr("Verified law quote text."),
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A-1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-gamma", "1.0", "G-1")},
				Relation: "equivalent",
				Source:   "invented-cross",
				Resolved: false,
			},
			{
				EdgeKind: downstream.EdgeWithinVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A-1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-alpha", "2.0", "A-2")},
				Relation: "moved-to",
				Source:   "invented-within",
				Resolved: true,
				Evidence: strPtr("Public withdrawal note"),
			},
		},
	}
}

func TestIdentity_RoundTrip(t *testing.T) {
	input := sampleIdentity()
	var first bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&first, input))

	lines := strings.Split(strings.TrimSuffix(first.String(), "\n"), "\n")
	require.Len(t, lines, 8)
	require.Contains(t, lines[0], `"kind":"header"`)
	require.Contains(t, lines[1], `"kind":"control"`)
	require.Contains(t, lines[2], `"kind":"control"`)
	require.Contains(t, lines[3], `"kind":"edge"`)
	require.Contains(t, lines[4], `"kind":"edge"`)
	require.Contains(t, lines[5], `"kind":"edge"`)
	require.Contains(t, lines[6], `"kind":"version"`)
	require.Contains(t, lines[7], `"kind":"version"`)
	require.Contains(t, lines[1], `\u000a`)
	require.Contains(t, lines[1], `<&>`)
	require.NotContains(t, lines[1], `\u003c`)

	got, err := downstream.ReadIdentity(bytes.NewReader(first.Bytes()))
	require.NoError(t, err)

	var second bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&second, got))
	require.Equal(t, first.Bytes(), second.Bytes())

	gotAgain, err := downstream.ReadIdentity(bytes.NewReader(second.Bytes()))
	require.NoError(t, err)
	require.Equal(t, got, gotAgain)
}

func TestChanges_RoundTrip(t *testing.T) {
	baseline := downstream.Changes{
		Header: downstream.ChangesHeader{
			Version:  1,
			Rel:      "20990101",
			Previous: nil,
			Baseline: true,
		},
	}
	var baseBuf bytes.Buffer
	require.NoError(t, downstream.WriteChanges(&baseBuf, baseline))
	gotBase, err := downstream.ReadChanges(bytes.NewReader(baseBuf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, baseline, gotBase)

	full := downstream.Changes{
		Header: downstream.ChangesHeader{
			Version: 1,
			Rel:     "20990102",
			Previous: &downstream.PreviousRelease{
				Rel:            "20990101",
				IdentitySHA256: strings.Repeat("a", 64),
			},
			Baseline: false,
		},
		Records: []downstream.ChangeRecord{
			{Kind: downstream.ChangeVersionSuperseded, VersionSuccessor: versionKeyPtr("fw-alpha", "2.0"), VersionPredecessor: versionKeyPtr("fw-alpha", "1.0"), Change: downstream.LineageAdded},
			{Kind: downstream.ChangeVersionRemoved, VersionID: versionKeyPtr("fw-old", "1.0")},
			{Kind: downstream.ChangeVersionChanged, VersionID: versionKeyPtr("fw-alpha", "2.0"), Fields: []string{"access", "name"}, Access: &downstream.AccessChange{Before: downstream.AccessFree, After: downstream.AccessLicensed}},
			{Kind: downstream.ChangeVersionAmended, VersionSuccessor: versionKeyPtr("fw-alpha", "2.1"), VersionPredecessor: versionKeyPtr("fw-alpha", "2.0"), Change: downstream.LineageRemoved},
			{Kind: downstream.ChangeVersionAdded, VersionID: versionKeyPtr("fw-new", "1.0")},
			{Kind: downstream.ChangeEdgeRemoved, EdgeKind: downstream.EdgeControlLaw, From: controlKeyPtr("fw-alpha", "2.0", "A-1"), To: &downstream.EdgeTarget{Law: &downstream.LawKey{Country: "vn", Key: "vn:doc-1", Anchor: "dieu-1"}}, Relation: "related", Source: downstream.SourceReviewedKnowledge},
			{Kind: downstream.ChangeEdgeChanged, EdgeKind: downstream.EdgeWithinVersion, From: controlKeyPtr("fw-alpha", "2.0", "A-1"), To: &downstream.EdgeTarget{Control: controlKeyPtr("fw-alpha", "2.0", "A-2")}, Relation: "related", Source: "invented", Fields: []string{"evidence", "resolved"}},
			{Kind: downstream.ChangeEdgeAdded, EdgeKind: downstream.EdgeCrossVersion, From: controlKeyPtr("fw-alpha", "2.0", "A-1"), To: &downstream.EdgeTarget{Control: controlKeyPtr("fw-beta", "1.0", "B-1")}, Relation: "subset", Source: "invented"},
			{Kind: downstream.ChangeControlSuperseded, ControlSuccessor: controlKeyPtr("fw-alpha", "2.0", "A-2"), ControlPredecessor: controlKeyPtr("fw-alpha", "1.0", "A-1"), Change: downstream.LineageAdded},
			{Kind: downstream.ChangeControlRemoved, ControlID: controlKeyPtr("fw-alpha", "2.0", "A-9")},
			{Kind: downstream.ChangeControlChanged, ControlID: controlKeyPtr("fw-alpha", "2.0", "A-1"), Fields: []string{"ordinal", "title"}},
			{Kind: downstream.ChangeControlAmended, ControlSuccessor: controlKeyPtr("fw-alpha", "2.1", "A-1"), ControlPredecessor: controlKeyPtr("fw-alpha", "2.0", "A-1"), Change: downstream.LineageRemoved},
			{Kind: downstream.ChangeControlAdded, ControlID: controlKeyPtr("fw-alpha", "2.0", "A-3")},
		},
	}

	var first bytes.Buffer
	require.NoError(t, downstream.WriteChanges(&first, full))

	got, err := downstream.ReadChanges(bytes.NewReader(first.Bytes()))
	require.NoError(t, err)
	require.Len(t, got.Records, 13)

	var second bytes.Buffer
	require.NoError(t, downstream.WriteChanges(&second, got))
	require.Equal(t, first.Bytes(), second.Bytes())

	gotAgain, err := downstream.ReadChanges(bytes.NewReader(second.Bytes()))
	require.NoError(t, err)
	require.Equal(t, got, gotAgain)
}

func TestReadIdentity_Rules(t *testing.T) {
	validHeader := `{"kind":"header","law_basis":{"vn":"20990101"},"rel":"20990102","version":1}`
	validFreeVersion := `{"access":"free","amends":null,"id":{"code":"fw-a","version":"1.0"},"kind":"version","language":"en","licence_kind":"cc-by-4.0","licence_url":"https://example.invalid/l","name":"A","ordinal":1,"publisher":"Pub","released":"2099-01-01","supersedes":null}` //nolint:misspell // Wire format uses design field names.
	validLicVersion := `{"access":"licensed","amends":null,"id":{"code":"fw-b","version":"1.0"},"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,"name":"B","ordinal":1,"publisher":"Pub","released":null,"supersedes":null}`                           //nolint:misspell // Wire format uses design field names.
	validFreeCtrl := `{"amends":null,"control_kind":"control","id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"text":{"body":"b","notes":[],"tables":[],"title_original":"t"},"title":{"terms":"pending","value":"v"}}`
	validLicCtrl := `{"amends":null,"control_kind":"control","id":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"title":{"terms":"pending","value":""}}`
	validLawEdge := `{"edge_kind":"control_law","evidence":"law quote","from":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"reviewed-knowledge","to":{"anchor":"dieu-1","country":"vn","key":"vn:doc-1"}}`

	good := strings.Join([]string{validHeader, validFreeCtrl, validLicCtrl, validLawEdge, validFreeVersion, validLicVersion}, "\n") + "\n"
	got, err := downstream.ReadIdentity(strings.NewReader(good))
	require.NoError(t, err)
	require.Len(t, got.Versions, 2)
	require.Len(t, got.Controls, 2)
	require.Len(t, got.Edges, 1)

	refused := []struct {
		name string
		data string
	}{
		{"unknown top field", `{"extra":1,"kind":"header","law_basis":{},"rel":"20990102","version":1}` + "\n"},
		{"unknown nested field", validHeader + "\n" + `{"access":"licensed","amends":null,"id":{"code":"fw-b","extra":"x","version":"1.0"},"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,"name":"B","ordinal":1,"publisher":"Pub","released":null,"supersedes":null}` + "\n"}, //nolint:misspell // Wire format uses design field names.
		{"unknown kind", validHeader + "\n" + `{"kind":"other"}` + "\n"},
		{"unlisted optional text null on licensed", validHeader + "\n" + `{"amends":null,"control_kind":"control","id":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"text":null,"title":{"terms":"pending","value":""}}` + "\n" + validLicVersion + "\n"},
		{"text present on licensed control", validHeader + "\n" + `{"amends":null,"control_kind":"control","id":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"text":{"body":"b","notes":[],"tables":[],"title_original":"t"},"title":{"terms":"pending","value":""}}` + "\n" + validLicVersion + "\n"},
		{"text missing on free control", validHeader + "\n" + `{"amends":null,"control_kind":"control","id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"title":{"terms":"pending","value":"v"}}` + "\n" + validFreeVersion + "\n"},
		{"unlisted optional evidence null on edge", validHeader + "\n" + `{"edge_kind":"cross_version","evidence":null,"from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":false,"source":"invented","to":{"citation":"C-1","code":"fw-c","version":"1.0"}}` + "\n" + validFreeVersion + "\n"},
		{"evidence on licensed cross edge", validHeader + "\n" + `{"edge_kind":"cross_version","evidence":"leak","from":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"edge","relation":"related","resolved":false,"source":"invented","to":{"citation":"C-1","code":"fw-c","version":"1.0"}}` + "\n" + validLicVersion + "\n"},
		{"invalid code key", validHeader + "\n" + `{"access":"licensed","amends":null,"id":{"code":"BAD_CODE","version":"1.0"},"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,"name":"B","ordinal":1,"publisher":"Pub","released":null,"supersedes":null}` + "\n"},             //nolint:misspell // Wire format uses design field names.
		{"invalid released infinity", validHeader + "\n" + `{"access":"licensed","amends":null,"id":{"code":"fw-b","version":"1.0"},"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,"name":"B","ordinal":1,"publisher":"Pub","released":"-infinity","supersedes":null}` + "\n"}, //nolint:misspell // Wire format uses design field names.
		{"invalid law anchor with tilde", validHeader + "\n" + `{"edge_kind":"control_law","evidence":"law quote","from":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"reviewed-knowledge","to":{"anchor":"dieu-1~2","country":"vn","key":"vn:doc-1"}}` + "\n" + validLicVersion + "\n"},
		{"invalid title terms", validHeader + "\n" + `{"amends":null,"control_kind":"control","id":{"citation":"B-1","code":"fw-b","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"title":{"terms":"approved","value":""}}` + "\n" + validLicVersion + "\n"},
		{"duplicate version", validHeader + "\n" + validLicVersion + "\n" + validLicVersion + "\n"},
		{"wrong kind order", validHeader + "\n" + validLicVersion + "\n" + validLicCtrl + "\n"},
		{"wrong key order", validHeader + "\n" + validLicVersion + "\n" + validFreeVersion + "\n"},
		{"noncanonical spaces", `{"kind": "header","law_basis":{},"rel":"20990102","version":1}` + "\n"},
		{"noncanonical key order", `{"version":1,"kind":"header","law_basis":{},"rel":"20990102"}` + "\n"},
		{"noncanonical escape", validHeader + "\n" + strings.Replace(validFreeCtrl, `"body":"b"`, `"body":"\u0062"`, 1) + "\n" + validFreeVersion + "\n"},
		{"crlf line ending", validHeader + "\r\n"},
		{"missing trailing lf", validHeader},
		{"missing header empty", ""},
		{"missing header record first", validLicVersion + "\n"},
		{"repeated header", validHeader + "\n" + validHeader + "\n"},
	}

	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			out, readErr := downstream.ReadIdentity(strings.NewReader(tc.data))
			require.Error(t, readErr)
			require.Equal(t, downstream.Identity{}, out)
		})
	}
}

func TestReadChanges_Rules(t *testing.T) {
	validHeader := `{"baseline":false,"kind":"header","previous":{"identity_sha256":"` + strings.Repeat("a", 64) + `","rel":"20990101"},"rel":"20990102","version":1}`
	validBaseHeader := `{"baseline":true,"kind":"header","previous":null,"rel":"20990101","version":1}`
	validVerAdded := `{"id":{"code":"fw-a","version":"1.0"},"kind":"version_added"}`
	validVerChanged := `{"access":{"after":"licensed","before":"free"},"fields":["access"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}`

	got, err := downstream.ReadChanges(strings.NewReader(validHeader + "\n" + validVerAdded + "\n" + validVerChanged + "\n"))
	require.NoError(t, err)
	require.Len(t, got.Records, 2)

	refused := []struct {
		name string
		data string
	}{
		{"unknown field", `{"baseline":true,"extra":1,"kind":"header","previous":null,"rel":"20990101","version":1}` + "\n"},
		{"unknown kind", validHeader + "\n" + `{"id":{"code":"fw-a","version":"1.0"},"kind":"version_unknown"}` + "\n"},
		{"unlisted access without access field", validHeader + "\n" + `{"access":{"after":"licensed","before":"free"},"fields":["name"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}` + "\n"},
		{"missing access with access field", validHeader + "\n" + `{"fields":["access"],"id":{"code":"fw-a","version":"1.0"},"kind":"version_changed"}` + "\n"},
		{"invalid sha256", `{"baseline":false,"kind":"header","previous":{"identity_sha256":"not-hex","rel":"20990101"},"rel":"20990102","version":1}` + "\n"},
		{"unsorted fields", validHeader + "\n" + `{"fields":["title","ordinal"],"id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control_changed"}` + "\n"},
		{"duplicate record", validHeader + "\n" + validVerAdded + "\n" + validVerAdded + "\n"},
		{"wrong order", validHeader + "\n" + validVerChanged + "\n" + validVerAdded + "\n"},
		{"noncanonical json", `{"baseline": true,"kind":"header","previous":null,"rel":"20990101","version":1}` + "\n"},
		{"missing header", validVerAdded + "\n"},
		{"repeated header", validHeader + "\n" + validHeader + "\n"},
		{"baseline with record", validBaseHeader + "\n" + validVerAdded + "\n"},
		{"non-baseline with null previous", `{"baseline":false,"kind":"header","previous":null,"rel":"20990102","version":1}` + "\n"},
	}

	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			out, readErr := downstream.ReadChanges(strings.NewReader(tc.data))
			require.Error(t, readErr)
			require.Equal(t, downstream.Changes{}, out)
		})
	}
}

func TestWrite_RefusesDuplicatesAndOverBudget(t *testing.T) {
	dup := sampleIdentity()
	dup.Versions = append(dup.Versions, dup.Versions[0])
	var buf bytes.Buffer
	require.Error(t, downstream.WriteIdentity(&buf, dup))
	require.Empty(t, buf.Bytes())

	dupCh := downstream.Changes{
		Header: downstream.ChangesHeader{
			Version:  1,
			Rel:      "20990102",
			Previous: &downstream.PreviousRelease{Rel: "20990101", IdentitySHA256: strings.Repeat("b", 64)},
		},
		Records: []downstream.ChangeRecord{
			{Kind: downstream.ChangeVersionAdded, VersionID: versionKeyPtr("fw-a", "1.0")},
			{Kind: downstream.ChangeVersionAdded, VersionID: versionKeyPtr("fw-a", "1.0")},
		},
	}
	require.Error(t, downstream.WriteChanges(&buf, dupCh))
	require.Empty(t, buf.Bytes())

	overLine := downstream.Identity{
		Header: downstream.IdentityHeader{Version: 1, Rel: "20990102", LawBasis: map[string]string{}},
		Versions: []downstream.VersionRecord{{
			ID:          downstream.VersionKey{Code: "fw-a", Version: "1.0"},
			Name:        "A",
			Publisher:   "P",
			Language:    "en",
			Ordinal:     1,
			Access:      downstream.AccessFree,
			LicenceKind: "cc-by-4.0",
		}},
		Controls: []downstream.ControlRecord{{
			ID:          downstream.ControlKey{Code: "fw-a", Version: "1.0", Citation: "A-1"},
			ControlKind: "control",
			Ordinal:     1,
			Status:      "active",
			Title:       downstream.ControlTitle{Value: "T", Terms: downstream.TitleTermsPending},
			Text:        &downstream.ControlText{Body: strings.Repeat("x", downstream.MaxLineBytes), Notes: []string{}, Tables: []string{}},
		}},
	}
	require.Error(t, downstream.WriteIdentity(&buf, overLine))
	require.Empty(t, buf.Bytes())

	overLineRaw := `{"kind":"header","law_basis":{},"rel":"20990102","version":1}` + "\n" +
		`{"amends":null,"control_kind":"control","id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"text":{"body":"` +
		strings.Repeat("x", downstream.MaxLineBytes) +
		`","notes":[],"tables":[],"title_original":""},"title":{"terms":"pending","value":"T"}}` + "\n"
	_, err := downstream.ReadIdentity(strings.NewReader(overLineRaw))
	require.Error(t, err)

	bigBody := strings.Repeat("y", 700*1024)
	overFile := downstream.Identity{
		Header:   downstream.IdentityHeader{Version: 1, Rel: "20990102", LawBasis: map[string]string{}},
		Versions: overLine.Versions,
	}
	var rawFile strings.Builder
	rawFile.WriteString(`{"kind":"header","law_basis":{},"rel":"20990102","version":1}` + "\n")
	for i := 0; i < 100; i++ {
		cit := "C-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		overFile.Controls = append(overFile.Controls, downstream.ControlRecord{
			ID:          downstream.ControlKey{Code: "fw-a", Version: "1.0", Citation: cit},
			ControlKind: "control",
			Ordinal:     i + 1,
			Status:      "active",
			Title:       downstream.ControlTitle{Value: "T", Terms: downstream.TitleTermsPending},
			Text:        &downstream.ControlText{Body: bigBody, Notes: []string{}, Tables: []string{}},
		})
		rawFile.WriteString(`{"amends":null,"control_kind":"control","id":{"citation":"` + cit + `","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"text":{"body":"` + bigBody + `","notes":[],"tables":[],"title_original":""},"title":{"terms":"pending","value":"T"}}` + "\n")
	}
	require.Error(t, downstream.WriteIdentity(&buf, overFile))
	require.Empty(t, buf.Bytes())

	_, err = downstream.ReadIdentity(strings.NewReader(rawFile.String()))
	require.Error(t, err)
}
