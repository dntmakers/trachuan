package downstream_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/stretchr/testify/require"
)

func baseIdentity(rel string) downstream.Identity {
	return downstream.Identity{
		Header: downstream.IdentityHeader{
			Version:  1,
			Rel:      rel,
			LawBasis: map[string]string{"vn": "20990101"},
		},
		Versions: []downstream.VersionRecord{
			{
				ID:          downstream.VersionKey{Code: "fw-a", Version: "1.0"},
				Name:        "Alpha",
				Publisher:   "Pub",
				Language:    "en",
				Released:    strPtr("2099-01-01"),
				Ordinal:     1,
				Access:      downstream.AccessFree,
				LicenceKind: "cc-by-4.0",
				LicenceURL:  strPtr("https://example.invalid/cc-by4"),
				Supersedes:  versionKeyPtr("fw-a", "0.9"),
				Amends:      versionKeyPtr("fw-a", "0.8"),
			},
			{
				ID:          downstream.VersionKey{Code: "fw-b", Version: "1.0"},
				Name:        "Beta",
				Publisher:   "Pub",
				Language:    "en",
				Ordinal:     1,
				Access:      downstream.AccessFree,
				LicenceKind: "cc-by-4.0",
			},
		},
		Controls: []downstream.ControlRecord{
			{
				ID:          downstream.ControlKey{Code: "fw-a", Version: "1.0", Citation: "A-1"},
				ControlKind: "control",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Title 1", Terms: downstream.TitleTermsPending},
				Supersedes:  controlKeyPtr("fw-a", "0.9", "A-1"),
				Amends:      controlKeyPtr("fw-a", "0.8", "A-1"),
				Text:        &downstream.ControlText{TitleOriginal: "Orig", Body: "Body", Notes: []string{"n1"}, Tables: []string{}},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-b", Version: "1.0", Citation: "B-1"},
				ControlKind: "control",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Beta 1", Terms: downstream.TitleTermsPending},
				Text:        &downstream.ControlText{TitleOriginal: "Orig B", Body: "Body B", Notes: []string{}, Tables: []string{}},
			},
		},
		Edges: []downstream.EdgeRecord{
			{
				EdgeKind: downstream.EdgeWithinVersion,
				From:     downstream.ControlKey{Code: "fw-a", Version: "1.0", Citation: "A-1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-a", "1.0", "A-2")},
				Relation: "related",
				Source:   "invented",
				Resolved: false,
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-a", Version: "1.0", Citation: "A-1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-b", "1.0", "B-1")},
				Relation: "equivalent",
				Source:   "invented-src",
				Resolved: true,
				Evidence: strPtr("old note"),
			},
		},
	}
}

func TestCompare_BaselineAndEmpty(t *testing.T) {
	curr := baseIdentity("20990101")
	base, err := downstream.Compare(nil, curr)
	require.NoError(t, err)
	require.Equal(t, downstream.ChangesHeader{Version: 1, Rel: "20990101", Previous: nil, Baseline: true}, base.Header)
	require.Empty(t, base.Records)

	next := baseIdentity("20990102")
	var prevBytes bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&prevBytes, curr))
	sum := sha256.Sum256(prevBytes.Bytes())

	empty, err := downstream.Compare(&curr, next)
	require.NoError(t, err)
	require.Equal(t, downstream.ChangesHeader{
		Version:  1,
		Rel:      "20990102",
		Previous: &downstream.PreviousRelease{Rel: "20990101", IdentitySHA256: hex.EncodeToString(sum[:])},
		Baseline: false,
	}, empty.Header)
	require.Empty(t, empty.Records)
}

func TestCompare_AllChangeKindsAndRules(t *testing.T) {
	prev := baseIdentity("20990101")
	curr := baseIdentity("20990102")

	curr.Versions = append(curr.Versions, downstream.VersionRecord{
		ID:          downstream.VersionKey{Code: "fw-c", Version: "1.0"},
		Name:        "Gamma",
		Publisher:   "Pub",
		Language:    "en",
		Ordinal:     1,
		Access:      downstream.AccessLicensed,
		LicenceKind: "proprietary",
	})
	prev.Versions = append(prev.Versions, downstream.VersionRecord{
		ID:          downstream.VersionKey{Code: "fw-removed", Version: "1.0"},
		Name:        "Gone",
		Publisher:   "Pub",
		Language:    "en",
		Ordinal:     1,
		Access:      downstream.AccessLicensed,
		LicenceKind: "proprietary",
	})

	curr.Versions[0].Name = "Alpha Updated"
	curr.Versions[0].Released = nil
	curr.Versions[0].Supersedes = versionKeyPtr("fw-a", "0.95")
	curr.Versions[0].Amends = nil

	curr.Versions[1].Access = downstream.AccessLicensed
	curr.Controls[1].Text = nil

	curr.Controls[0].Title.Value = "Title 1 Updated"
	curr.Controls[0].Text.Body = "Body Updated"
	curr.Controls[0].Supersedes = controlKeyPtr("fw-a", "0.95", "A-1")
	curr.Controls[0].Amends = nil
	curr.Controls = append(curr.Controls, downstream.ControlRecord{
		ID:          downstream.ControlKey{Code: "fw-c", Version: "1.0", Citation: "C-1"},
		ControlKind: "control",
		Ordinal:     1,
		Status:      "active",
		Title:       downstream.ControlTitle{Value: "C1", Terms: downstream.TitleTermsPending},
	})
	prev.Controls = append(prev.Controls, downstream.ControlRecord{
		ID:          downstream.ControlKey{Code: "fw-removed", Version: "1.0", Citation: "R-1"},
		ControlKind: "control",
		Ordinal:     1,
		Status:      "active",
		Title:       downstream.ControlTitle{Value: "R1", Terms: downstream.TitleTermsPending},
	})

	curr.Edges[0].Resolved = true
	curr.Edges[0].Evidence = strPtr("new note")
	curr.Edges[1].Relation = "subset"
	curr.Edges[1].Evidence = nil

	got, err := downstream.Compare(&prev, curr)
	require.NoError(t, err)

	want := []downstream.ChangeRecord{
		{Kind: downstream.ChangeControlAdded, ControlID: controlKeyPtr("fw-c", "1.0", "C-1")},
		{Kind: downstream.ChangeControlAmended, ControlSuccessor: controlKeyPtr("fw-a", "1.0", "A-1"), ControlPredecessor: controlKeyPtr("fw-a", "0.8", "A-1"), Change: downstream.LineageRemoved},
		{Kind: downstream.ChangeControlChanged, ControlID: controlKeyPtr("fw-a", "1.0", "A-1"), Fields: []string{"text", "title"}},
		{Kind: downstream.ChangeControlRemoved, ControlID: controlKeyPtr("fw-removed", "1.0", "R-1")},
		{Kind: downstream.ChangeControlSuperseded, ControlSuccessor: controlKeyPtr("fw-a", "1.0", "A-1"), ControlPredecessor: controlKeyPtr("fw-a", "0.9", "A-1"), Change: downstream.LineageRemoved},
		{Kind: downstream.ChangeControlSuperseded, ControlSuccessor: controlKeyPtr("fw-a", "1.0", "A-1"), ControlPredecessor: controlKeyPtr("fw-a", "0.95", "A-1"), Change: downstream.LineageAdded},
		{Kind: downstream.ChangeEdgeAdded, EdgeKind: downstream.EdgeCrossVersion, From: controlKeyPtr("fw-a", "1.0", "A-1"), To: &downstream.EdgeTarget{Control: controlKeyPtr("fw-b", "1.0", "B-1")}, Relation: "subset", Source: "invented-src"},
		{Kind: downstream.ChangeEdgeChanged, EdgeKind: downstream.EdgeWithinVersion, From: controlKeyPtr("fw-a", "1.0", "A-1"), To: &downstream.EdgeTarget{Control: controlKeyPtr("fw-a", "1.0", "A-2")}, Relation: "related", Source: "invented", Fields: []string{"evidence", "resolved"}},
		{Kind: downstream.ChangeEdgeRemoved, EdgeKind: downstream.EdgeCrossVersion, From: controlKeyPtr("fw-a", "1.0", "A-1"), To: &downstream.EdgeTarget{Control: controlKeyPtr("fw-b", "1.0", "B-1")}, Relation: "equivalent", Source: "invented-src"},
		{Kind: downstream.ChangeVersionAdded, VersionID: versionKeyPtr("fw-c", "1.0")},
		{Kind: downstream.ChangeVersionAmended, VersionSuccessor: versionKeyPtr("fw-a", "1.0"), VersionPredecessor: versionKeyPtr("fw-a", "0.8"), Change: downstream.LineageRemoved},
		{Kind: downstream.ChangeVersionChanged, VersionID: versionKeyPtr("fw-a", "1.0"), Fields: []string{"name", "released"}},
		{Kind: downstream.ChangeVersionChanged, VersionID: versionKeyPtr("fw-b", "1.0"), Fields: []string{"access"}, Access: &downstream.AccessChange{Before: downstream.AccessFree, After: downstream.AccessLicensed}},
		{Kind: downstream.ChangeVersionRemoved, VersionID: versionKeyPtr("fw-removed", "1.0")},
		{Kind: downstream.ChangeVersionSuperseded, VersionSuccessor: versionKeyPtr("fw-a", "1.0"), VersionPredecessor: versionKeyPtr("fw-a", "0.9"), Change: downstream.LineageRemoved},
		{Kind: downstream.ChangeVersionSuperseded, VersionSuccessor: versionKeyPtr("fw-a", "1.0"), VersionPredecessor: versionKeyPtr("fw-a", "0.95"), Change: downstream.LineageAdded},
	}
	require.Equal(t, want, got.Records)

	var buf bytes.Buffer
	require.NoError(t, downstream.WriteChanges(&buf, got))
	decoded, err := downstream.ReadChanges(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, got, decoded)
}
