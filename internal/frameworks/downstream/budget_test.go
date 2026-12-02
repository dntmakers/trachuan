package downstream_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/stretchr/testify/require"
)

func TestIdentity_LineAndFileBudgets(t *testing.T) {
	version := downstream.VersionRecord{
		ID:          downstream.VersionKey{Code: "fw-a", Version: "1.0"},
		Name:        "A",
		Publisher:   "P",
		Language:    "en",
		Ordinal:     1,
		Access:      downstream.AccessFree,
		LicenceKind: "cc-by-4.0",
	}
	baseCtrlPrefix := `{"amends":null,"control_kind":"control","id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"text":{"body":"`
	baseCtrlSuffix := `","notes":[],"tables":[],"title_original":""},"title":{"terms":"pending","value":"T"}}` + "\n"
	headerLine := `{"kind":"header","law_basis":{},"rel":"20990102","version":1}` + "\n"
	versionLine := `{"access":"free","amends":null,"id":{"code":"fw-a","version":"1.0"},"kind":"version","language":"en","licence_kind":"cc-by-4.0","licence_url":null,"name":"A","ordinal":1,"publisher":"P","released":null,"supersedes":null}` + "\n" //nolint:misspell // Wire format uses design field names.

	exactBodyLen := downstream.MaxLineBytes - len(baseCtrlPrefix) - len(baseCtrlSuffix)
	exactID := downstream.Identity{
		Header:   downstream.IdentityHeader{Version: 1, Rel: "20990102", LawBasis: map[string]string{}},
		Versions: []downstream.VersionRecord{version},
		Controls: []downstream.ControlRecord{{
			ID:          downstream.ControlKey{Code: "fw-a", Version: "1.0", Citation: "A-1"},
			ControlKind: "control",
			Ordinal:     1,
			Status:      "active",
			Title:       downstream.ControlTitle{Value: "T", Terms: downstream.TitleTermsPending},
			Text:        &downstream.ControlText{Body: strings.Repeat("x", exactBodyLen), Notes: []string{}, Tables: []string{}},
		}},
	}
	var buf bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&buf, exactID))
	exactLines := bytes.Split(bytes.TrimSuffix(buf.Bytes(), []byte("\n")), []byte("\n"))
	require.Equal(t, downstream.MaxLineBytes, len(exactLines[1])+1)
	gotExact, err := downstream.ReadIdentity(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, exactID, gotExact)

	overID := exactID
	overID.Controls = []downstream.ControlRecord{exactID.Controls[0]}
	overID.Controls[0].Text = &downstream.ControlText{Body: strings.Repeat("x", exactBodyLen+1), Notes: []string{}, Tables: []string{}}
	buf.Reset()
	err = downstream.WriteIdentity(&buf, overID)
	require.ErrorContains(t, err, "line exceeds")
	require.Empty(t, buf.Bytes())

	overLineRaw := headerLine + baseCtrlPrefix + strings.Repeat("x", exactBodyLen+1) + baseCtrlSuffix + versionLine
	gotOverLine, err := downstream.ReadIdentity(strings.NewReader(overLineRaw))
	require.ErrorContains(t, err, "line exceeds")
	require.Equal(t, downstream.Identity{}, gotOverLine)

	bigBody := strings.Repeat("y", 700*1024)
	overFile := downstream.Identity{
		Header:   downstream.IdentityHeader{Version: 1, Rel: "20990102", LawBasis: map[string]string{}},
		Versions: []downstream.VersionRecord{version},
	}
	var rawFile strings.Builder
	rawFile.WriteString(headerLine)
	for i := 0; i < 100; i++ {
		cit := fmt.Sprintf("C-%03d", i)
		overFile.Controls = append(overFile.Controls, downstream.ControlRecord{
			ID:          downstream.ControlKey{Code: "fw-a", Version: "1.0", Citation: cit},
			ControlKind: "control",
			Ordinal:     i + 1,
			Status:      "active",
			Title:       downstream.ControlTitle{Value: "T", Terms: downstream.TitleTermsPending},
			Text:        &downstream.ControlText{Body: bigBody, Notes: []string{}, Tables: []string{}},
		})
		fmt.Fprintf(&rawFile, `{"amends":null,"control_kind":"control","id":{"citation":%q,"code":"fw-a","version":"1.0"},"kind":"control","ordinal":%d,"parent":null,"status":"active","supersedes":null,"text":{"body":"%s","notes":[],"tables":[],"title_original":""},"title":{"terms":"pending","value":"T"}}`+"\n", cit, i+1, bigBody)
	}
	rawFile.WriteString(versionLine)

	buf.Reset()
	err = downstream.WriteIdentity(&buf, overFile)
	require.ErrorContains(t, err, "file exceeds")
	require.Empty(t, buf.Bytes())

	gotOverFile, err := downstream.ReadIdentity(strings.NewReader(rawFile.String()))
	require.ErrorContains(t, err, "file exceeds")
	require.Equal(t, downstream.Identity{}, gotOverFile)
}

func TestChanges_LineAndFileBudgets(t *testing.T) {
	header := downstream.ChangesHeader{
		Version:  1,
		Rel:      "20990102",
		Previous: &downstream.PreviousRelease{Rel: "20990101", IdentitySHA256: strings.Repeat("a", 64)},
	}
	headerLine := `{"baseline":false,"kind":"header","previous":{"identity_sha256":"` + strings.Repeat("a", 64) + `","rel":"20990101"},"rel":"20990102","version":1}` + "\n"
	edgePrefix := `{"edge_kind":"cross_version","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge_added","relation":"related","source":"`
	edgeSuffix := `","to":{"citation":"B-1","code":"fw-b","version":"1.0"}}` + "\n"

	exactSrcLen := downstream.MaxLineBytes - len(edgePrefix) - len(edgeSuffix)
	exactCh := downstream.Changes{
		Header: header,
		Records: []downstream.ChangeRecord{{
			Kind:     downstream.ChangeEdgeAdded,
			EdgeKind: downstream.EdgeCrossVersion,
			From:     controlKeyPtr("fw-a", "1.0", "A-1"),
			To:       &downstream.EdgeTarget{Control: controlKeyPtr("fw-b", "1.0", "B-1")},
			Relation: "related",
			Source:   strings.Repeat("s", exactSrcLen),
		}},
	}
	var buf bytes.Buffer
	require.NoError(t, downstream.WriteChanges(&buf, exactCh))
	exactLines := bytes.Split(bytes.TrimSuffix(buf.Bytes(), []byte("\n")), []byte("\n"))
	require.Equal(t, downstream.MaxLineBytes, len(exactLines[1])+1)
	gotExact, err := downstream.ReadChanges(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, exactCh, gotExact)

	overCh := exactCh
	overCh.Records = []downstream.ChangeRecord{exactCh.Records[0]}
	overCh.Records[0].Source = strings.Repeat("s", exactSrcLen+1)
	buf.Reset()
	err = downstream.WriteChanges(&buf, overCh)
	require.ErrorContains(t, err, "line exceeds")
	require.Empty(t, buf.Bytes())

	overLineRaw := headerLine + edgePrefix + strings.Repeat("s", exactSrcLen+1) + edgeSuffix
	gotOverLine, err := downstream.ReadChanges(strings.NewReader(overLineRaw))
	require.ErrorContains(t, err, "line exceeds")
	require.Equal(t, downstream.Changes{}, gotOverLine)

	bigSrc := strings.Repeat("s", 700*1024)
	overFile := downstream.Changes{Header: header}
	var rawFile strings.Builder
	rawFile.WriteString(headerLine)
	for i := 0; i < 100; i++ {
		src := fmt.Sprintf("src-%03d-%s", i, bigSrc)
		overFile.Records = append(overFile.Records, downstream.ChangeRecord{
			Kind:     downstream.ChangeEdgeAdded,
			EdgeKind: downstream.EdgeCrossVersion,
			From:     controlKeyPtr("fw-a", "1.0", "A-1"),
			To:       &downstream.EdgeTarget{Control: controlKeyPtr("fw-b", "1.0", "B-1")},
			Relation: "related",
			Source:   src,
		})
		rawFile.WriteString(edgePrefix + src + edgeSuffix)
	}

	buf.Reset()
	err = downstream.WriteChanges(&buf, overFile)
	require.ErrorContains(t, err, "file exceeds")
	require.Empty(t, buf.Bytes())

	gotOverFile, err := downstream.ReadChanges(strings.NewReader(rawFile.String()))
	require.ErrorContains(t, err, "file exceeds")
	require.Equal(t, downstream.Changes{}, gotOverFile)
}
