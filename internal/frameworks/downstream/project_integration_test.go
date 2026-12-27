//go:build integration

package downstream_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func openSchemaDB(t *testing.T, schemaVersion int) *pgx.Conn {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testpg.NewDatabase(t, "vector"))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, conn.Close(context.Background()))
	})
	require.NoError(t, schema.ApplyVersion(ctx, conn, schemaVersion, 1024))
	return conn
}

func insertReleaseRow(t *testing.T, conn *pgx.Conn, rel string, schemaVersion int, fwCount, verCount, ctrlCount int) {
	t.Helper()
	set := testfixture.RecipeFixture(t, "retrieval", 2)
	_, err := conn.Exec(t.Context(), `INSERT INTO release(
 singleton,kind,rel,schema_version,snapshot_recipe,parse_recipe,relate_recipe,chunk_recipe,embed_recipe,dense_recipe,lexical_recipe,retrieval_recipe,
 snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count,version_count,control_count,built_at)
 VALUES(true,'frameworks',$9,$10,$1,$2,$3,$4,$5,$6,$7,$8,
 repeat('a',64),repeat('b',64),repeat('c',64),repeat('d',64),repeat('e',64),$11,$12,$13,now())`, append(set.Columns(), rel, schemaVersion, fwCount, verCount, ctrlCount)...)
	require.NoError(t, err)
}

func projectReadOnly(t *testing.T, conn *pgx.Conn, rel string) (downstream.Identity, error) {
	t.Helper()
	ctx := context.Background()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	return downstream.Project(ctx, tx, rel)
}

type syntheticSeedOptions struct {
	alpha2Access string
	reverseIDs   bool
}

func seedFullSchema2(t *testing.T, conn *pgx.Conn, opts syntheticSeedOptions) {
	t.Helper()
	ctx := context.Background()
	alpha2Access := opts.alpha2Access
	if alpha2Access == "" {
		alpha2Access = downstream.AccessFree
	}
	insertReleaseRow(t, conn, "20990102", 2, 2, 4, 7)

	fwAlphaID, fwGammaID := 1, 2
	vA1, vA2, vG1, vG11 := 1, 2, 3, 4
	cA1, cSec1, cA21, cA211, cA22, cG1, cG11 := 1, 2, 3, 4, 5, 6, 7
	eWithin, eCrossFree, eCrossDep, eCrossLicDep, eCrossEmptyLic, eUnresolved, eUnresolvedPresent, eLicNoEv, eLaw := 1, 2, 3, 4, 5, 6, 7, 8, 9

	if opts.reverseIDs {
		fwAlphaID, fwGammaID = 202, 101
		vA1, vA2, vG1, vG11 = 44, 33, 22, 11
		cA1, cSec1, cA21, cA211, cA22, cG1, cG11 = 770, 660, 550, 440, 330, 220, 110
		eWithin, eCrossFree, eCrossDep, eCrossLicDep, eCrossEmptyLic, eUnresolved, eUnresolvedPresent, eLicNoEv, eLaw = 901, 802, 703, 604, 505, 406, 307, 208, 109
	}

	frameworks := []struct {
		id              int
		code, name, pub string
	}{
		{fwAlphaID, "fw-alpha", "Invented Alpha", "Invented Org"},
		{fwGammaID, "fw-gamma", "Invented Gamma", "Invented Standards"},
	}
	if opts.reverseIDs {
		frameworks[0], frameworks[1] = frameworks[1], frameworks[0]
	}
	for _, fw := range frameworks {
		_, err := conn.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES($1,$2,$3,$4,'{}')`,
			fw.id, fw.code, fw.name, fw.pub)
		require.NoError(t, err)
	}

	type verRow struct {
		id                               int
		code, ver, lang, access, licKind string
		licURL                           *string
		released                         string
		ordinal                          int
		supersedes, amends               *int
	}
	vers := []verRow{
		{vA1, "fw-alpha", "1.0", "en", downstream.AccessFree, "cc-by-4.0", strPtr("https://example.invalid/cc-by-4"), "2099-01-01", 1, nil, nil},
		{vA2, "fw-alpha", "2.0", "en", alpha2Access, "cc-by-4.0", nil, "-infinity", 2, &vA1, nil},
		{vG1, "fw-gamma", "1.0", "en", downstream.AccessLicensed, "proprietary", nil, "2099-01-03", 1, nil, nil},
		{vG11, "fw-gamma", "1.1", "en", downstream.AccessLicensed, "proprietary", nil, "-infinity", 2, nil, &vG1},
	}
	if opts.reverseIDs {
		vers = []verRow{vers[2], vers[3], vers[0], vers[1]}
	}
	for _, v := range vers {
		//nolint:misspell // Database column names.
		_, err := conn.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,licence_url,released,ordinal,supersedes_id,amends_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8::date,$9,$10,$11)`,
			v.id, v.code, v.ver, v.lang, v.access, v.licKind, v.licURL, v.released, v.ordinal, v.supersedes, v.amends)
		require.NoError(t, err)
	}

	type ctrlRow struct {
		id, verID                int
		parentID                 *int
		ordinal                  int
		cit, kind, title, status string
		supersedes, amends       *int
		titleOrig, body          string
		notes, tables            []string
	}
	ctrls := []ctrlRow{
		{cA1, vA1, nil, 1, "A.1", "control", "Alpha one", "active", nil, nil, "Orig A.1", "Body A.1", []string{}, []string{}},
		{cSec1, vA2, nil, 1, "SEC-1", "section", "Section one", "active", nil, nil, "Orig SEC-1", "Section body", []string{}, []string{}},
		{cA21, vA2, &cSec1, 1, "A.1", "control", "Alpha two one", "active", &cA1, nil, "Orig A.1 v2", "Body A.1 v2", []string{"Note 1", "Note 2"}, []string{"|a|b|"}},
		{cA211, vA2, &cA21, 1, "A.1.1", "subcontrol", "", "active", nil, &cA1, "Orig A.1.1", "Body A.1.1", []string{}, []string{}},
		{cA22, vA2, &cSec1, 2, "A.2", "control", "Alpha two two", "withdrawn", nil, nil, "Orig A.2", "Body A.2", []string{}, []string{}},
		{cG1, vG1, nil, 1, "G.1", "control", "Gamma one", "active", nil, nil, "MARKER_TITLE_G1", "MARKER_BODY_G1", []string{"MARKER_NOTE_G1"}, []string{"MARKER_TABLE_G1"}},
		{cG11, vG11, nil, 1, "G.1", "control", "Gamma one point one", "active", nil, &cG1, "MARKER_TITLE_G11", "MARKER_BODY_G11", []string{"MARKER_NOTE_G11"}, []string{"MARKER_TABLE_G11"}},
	}
	if opts.reverseIDs {
		ctrls = []ctrlRow{ctrls[5], ctrls[6], ctrls[0], ctrls[1], ctrls[4], ctrls[2], ctrls[3]}
	}
	for _, c := range ctrls {
		_, err := conn.Exec(ctx, `INSERT INTO control(id,version_id,parent_id,ordinal,citation,citation_norm,kind,title,status,supersedes_id,amends_id)
 VALUES($1,$2,$3,$4,$5,upper(replace($5,' ','')),$6,$7,$8,$9,$10)`,
			c.id, c.verID, c.parentID, c.ordinal, c.cit, c.kind, c.title, c.status, c.supersedes, c.amends)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES($1,$2,$3,$4,$5)`,
			c.id, c.titleOrig, c.body, c.notes, c.tables)
		require.NoError(t, err)
	}

	_, err := conn.Exec(ctx, `INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101'),('th','20990101')`)
	require.NoError(t, err)

	_, err = conn.Exec(ctx, `UPDATE release SET versions_sealed=true`)
	require.NoError(t, err)

	type ctrlEdgeRow struct {
		id                         int
		kind                       string
		fromCode, fromVer, fromCit string
		toCode, toVer, toCit       string
		relation, source           string
		fromVID, toVID             *int
		resolved                   bool
		hasEvidence                bool
		evidence                   string
		deps                       []int64
		textSource                 *string
	}
	ctrlEdges := []ctrlEdgeRow{
		{eWithin, downstream.EdgeWithinVersion, "fw-alpha", "2.0", "A.2", "fw-alpha", "2.0", "A.1", "moved-to", "invented-within", &vA2, &vA2, true, true, "Public within-version note", []int64{}, nil},
		{eCrossFree, downstream.EdgeCrossVersion, "fw-alpha", "2.0", "A.1", "fw-alpha", "1.0", "A.1", "equivalent", "invented-cross", &vA2, &vA1, true, true, "Public cross-version note", []int64{}, strPtr("ocr")},
		{eCrossDep, downstream.EdgeCrossVersion, "fw-alpha", "2.0", "A.1.1", "fw-alpha", "1.0", "A.1", "subset", "invented-dep", &vA2, &vA1, true, true, "MARKER_DEPENDENT_EVIDENCE", []int64{int64(vG1)}, nil},
		{eCrossLicDep, downstream.EdgeCrossVersion, "fw-alpha", "2.0", "A.1", "fw-gamma", "1.0", "G.1", "related", "invented-lic-dep", &vA2, &vG1, true, true, "MARKER_LIC_EDGE_EVIDENCE", []int64{int64(vG1)}, nil},
		{eCrossEmptyLic, downstream.EdgeCrossVersion, "fw-alpha", "1.0", "A.1", "fw-gamma", "1.0", "G.1", "intersects", "invented-empty-dep-lic", &vA1, &vG1, true, true, "MARKER_EMPTY_DEP_LIC_ENDPOINT", []int64{}, nil},
		{eUnresolved, downstream.EdgeCrossVersion, "fw-alpha", "2.0", "A.1", "fw-absent", "9.0", "X.1", "related", "invented-unresolved", &vA2, nil, false, true, "MARKER_ABSENT_ENDPOINT_EVIDENCE", []int64{}, nil},
		{eUnresolvedPresent, downstream.EdgeCrossVersion, "fw-alpha", "2.0", "A.1", "fw-alpha", "1.0", "A.99", "related", "invented-unresolved-present", &vA2, nil, false, true, "MARKER_UNRESOLVED_PRESENT_FREE_EVIDENCE", []int64{}, nil},
		{eLicNoEv, downstream.EdgeCrossVersion, "fw-gamma", "1.1", "G.1", "fw-alpha", "1.0", "A.1", "related", "invented-lic-no-ev", &vG11, &vA1, true, false, "", nil, nil},
	}
	if opts.reverseIDs {
		for i, j := 0, len(ctrlEdges)-1; i < j; i, j = i+1, j-1 {
			ctrlEdges[i], ctrlEdges[j] = ctrlEdges[j], ctrlEdges[i]
		}
	}
	for _, e := range ctrlEdges {
		_, err = conn.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			e.id, e.kind, e.fromCode, e.fromVer, e.fromCit, e.toCode, e.toVer, e.toCit, e.relation, e.source, e.fromVID, e.toVID, e.resolved)
		require.NoError(t, err)
		if e.hasEvidence {
			_, err = conn.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES($1,$2,$3,$4,$5)`,
				e.id, e.kind, e.evidence, e.deps, e.textSource)
			require.NoError(t, err)
		}
	}

	_, err = conn.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES($1,'control_law','fw-gamma','1.0','G.1','vn','vn:vbpl:1','dieu-5/diem-đ','related','reviewed-knowledge',$2,true)`,
		eLaw, vG1)
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES($1,'control_law','Verified Vietnamese law quote.','{}',NULL)`,
		eLaw)
	require.NoError(t, err)
}

func expectedGoldenIdentity() downstream.Identity {
	return downstream.Identity{
		Header: downstream.IdentityHeader{
			Version:  downstream.FormatVersion,
			Rel:      "20990102",
			LawBasis: map[string]string{"vn": "20990101"},
		},
		Versions: []downstream.VersionRecord{
			{
				ID:          downstream.VersionKey{Code: "fw-alpha", Version: "1.0"},
				Name:        "Invented Alpha",
				Publisher:   "Invented Org",
				Language:    "en",
				Released:    strPtr("2099-01-01"),
				Ordinal:     1,
				Access:      downstream.AccessFree,
				LicenceKind: "cc-by-4.0",
				LicenceURL:  strPtr("https://example.invalid/cc-by-4"),
			},
			{
				ID:          downstream.VersionKey{Code: "fw-alpha", Version: "2.0"},
				Name:        "Invented Alpha",
				Publisher:   "Invented Org",
				Language:    "en",
				Released:    nil,
				Ordinal:     2,
				Access:      downstream.AccessFree,
				LicenceKind: "cc-by-4.0",
				LicenceURL:  nil,
				Supersedes:  versionKeyPtr("fw-alpha", "1.0"),
			},
			{
				ID:          downstream.VersionKey{Code: "fw-gamma", Version: "1.0"},
				Name:        "Invented Gamma",
				Publisher:   "Invented Standards",
				Language:    "en",
				Released:    strPtr("2099-01-03"),
				Ordinal:     1,
				Access:      downstream.AccessLicensed,
				LicenceKind: "proprietary",
				LicenceURL:  nil,
			},
			{
				ID:          downstream.VersionKey{Code: "fw-gamma", Version: "1.1"},
				Name:        "Invented Gamma",
				Publisher:   "Invented Standards",
				Language:    "en",
				Released:    nil,
				Ordinal:     2,
				Access:      downstream.AccessLicensed,
				LicenceKind: "proprietary",
				LicenceURL:  nil,
				Amends:      versionKeyPtr("fw-gamma", "1.0"),
			},
		},
		Controls: []downstream.ControlRecord{
			{
				ID:          downstream.ControlKey{Code: "fw-alpha", Version: "1.0", Citation: "A.1"},
				ControlKind: "control",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Alpha one", Terms: downstream.TitleTermsPending},
				Text:        &downstream.ControlText{TitleOriginal: "Orig A.1", Body: "Body A.1", Notes: []string{}, Tables: []string{}},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.1"},
				ControlKind: "control",
				Parent:      controlKeyPtr("fw-alpha", "2.0", "SEC-1"),
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Alpha two one", Terms: downstream.TitleTermsPending},
				Supersedes:  controlKeyPtr("fw-alpha", "1.0", "A.1"),
				Text:        &downstream.ControlText{TitleOriginal: "Orig A.1 v2", Body: "Body A.1 v2", Notes: []string{"Note 1", "Note 2"}, Tables: []string{"|a|b|"}},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.1.1"},
				ControlKind: "subcontrol",
				Parent:      controlKeyPtr("fw-alpha", "2.0", "A.1"),
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "", Terms: downstream.TitleTermsPending},
				Amends:      controlKeyPtr("fw-alpha", "1.0", "A.1"),
				Text:        &downstream.ControlText{TitleOriginal: "Orig A.1.1", Body: "Body A.1.1", Notes: []string{}, Tables: []string{}},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.2"},
				ControlKind: "control",
				Parent:      controlKeyPtr("fw-alpha", "2.0", "SEC-1"),
				Ordinal:     2,
				Status:      "withdrawn",
				Title:       downstream.ControlTitle{Value: "Alpha two two", Terms: downstream.TitleTermsPending},
				Text:        &downstream.ControlText{TitleOriginal: "Orig A.2", Body: "Body A.2", Notes: []string{}, Tables: []string{}},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "SEC-1"},
				ControlKind: "section",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Section one", Terms: downstream.TitleTermsPending},
				Text:        &downstream.ControlText{TitleOriginal: "Orig SEC-1", Body: "Section body", Notes: []string{}, Tables: []string{}},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-gamma", Version: "1.0", Citation: "G.1"},
				ControlKind: "control",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Gamma one", Terms: downstream.TitleTermsPending},
			},
			{
				ID:          downstream.ControlKey{Code: "fw-gamma", Version: "1.1", Citation: "G.1"},
				ControlKind: "control",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Gamma one point one", Terms: downstream.TitleTermsPending},
				Amends:      controlKeyPtr("fw-gamma", "1.0", "G.1"),
			},
		},
		Edges: []downstream.EdgeRecord{
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "1.0", Citation: "A.1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-gamma", "1.0", "G.1")},
				Relation: "intersects",
				Source:   "invented-empty-dep-lic",
				Resolved: true,
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-absent", "9.0", "X.1")},
				Relation: "related",
				Source:   "invented-unresolved",
				Resolved: false,
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-alpha", "1.0", "A.1")},
				Relation: "equivalent",
				Source:   "invented-cross",
				Resolved: true,
				Evidence: strPtr("Public cross-version note"),
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-alpha", "1.0", "A.99")},
				Relation: "related",
				Source:   "invented-unresolved-present",
				Resolved: false,
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-gamma", "1.0", "G.1")},
				Relation: "related",
				Source:   "invented-lic-dep",
				Resolved: true,
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.1.1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-alpha", "1.0", "A.1")},
				Relation: "subset",
				Source:   "invented-dep",
				Resolved: true,
			},
			{
				EdgeKind: downstream.EdgeWithinVersion,
				From:     downstream.ControlKey{Code: "fw-alpha", Version: "2.0", Citation: "A.2"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-alpha", "2.0", "A.1")},
				Relation: "moved-to",
				Source:   "invented-within",
				Resolved: true,
				Evidence: strPtr("Public within-version note"),
			},
			{
				EdgeKind: downstream.EdgeControlLaw,
				From:     downstream.ControlKey{Code: "fw-gamma", Version: "1.0", Citation: "G.1"},
				To:       downstream.EdgeTarget{Law: &downstream.LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5/diem-đ"}},
				Relation: "related",
				Source:   downstream.SourceReviewedKnowledge,
				Resolved: true,
				Evidence: strPtr("Verified Vietnamese law quote."),
			},
			{
				EdgeKind: downstream.EdgeCrossVersion,
				From:     downstream.ControlKey{Code: "fw-gamma", Version: "1.1", Citation: "G.1"},
				To:       downstream.EdgeTarget{Control: controlKeyPtr("fw-alpha", "1.0", "A.1")},
				Relation: "related",
				Source:   "invented-lic-no-ev",
				Resolved: true,
			},
		},
	}
}

func TestProject_GoldenAndRoundTrip(t *testing.T) {
	conn := openSchemaDB(t, 2)
	seedFullSchema2(t, conn, syntheticSeedOptions{})

	got, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	require.Equal(t, expectedGoldenIdentity(), got)

	var written bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&written, got))

	decoded, err := downstream.ReadIdentity(bytes.NewReader(written.Bytes()))
	require.NoError(t, err)
	require.Equal(t, got, decoded)

	var rewritten bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&rewritten, decoded))
	require.Equal(t, written.Bytes(), rewritten.Bytes())
}

func TestProject_AllLicensedEditions(t *testing.T) {
	conn := openSchemaDB(t, 2)
	ctx := context.Background()
	insertReleaseRow(t, conn, "20990102", 2, 1, 2, 2)
	//nolint:misspell // Database column name.
	_, err := conn.Exec(ctx, `
 INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-gamma','Invented Gamma','Invented Standards','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
  VALUES(1,'fw-gamma','1.0','en','licensed','proprietary','2099-01-01',1),
        (2,'fw-gamma','1.1','en','licensed','proprietary','-infinity',2);
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
  VALUES(1,1,1,'G.1','G.1','control','Gamma one','active'),
        (2,2,1,'G.1','G.1','control','Gamma one point one','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables)
  VALUES(1,'MARKER_ALL_LIC_T1','MARKER_ALL_LIC_B1','{MARKER_ALL_LIC_N1}','{MARKER_ALL_LIC_TAB1}'),
        (2,'MARKER_ALL_LIC_T2','MARKER_ALL_LIC_B2','{}','{}');
 INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101');
 UPDATE release SET versions_sealed=true;
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
  VALUES(1,'cross_version','fw-gamma','1.1','G.1','fw-gamma','1.0','G.1','equivalent','invented-lic',2,1,true);
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
  VALUES(1,'cross_version','MARKER_ALL_LIC_EV','{1,2}',NULL);
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
  VALUES(2,'control_law','fw-gamma','1.0','G.1','vn','vn:vbpl:1','dieu-5','related','reviewed-knowledge',1,true);
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
  VALUES(2,'control_law','Verified law quote for licensed control.','{}',NULL);`)
	require.NoError(t, err)

	got, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	require.Len(t, got.Versions, 2)
	require.Len(t, got.Controls, 2)
	for _, c := range got.Controls {
		require.Nil(t, c.Text)
	}
	require.Len(t, got.Edges, 2)
	require.Equal(t, downstream.EdgeControlLaw, got.Edges[0].EdgeKind)
	require.NotNil(t, got.Edges[0].Evidence)
	require.Equal(t, "Verified law quote for licensed control.", *got.Edges[0].Evidence)
	require.Equal(t, downstream.EdgeCrossVersion, got.Edges[1].EdgeKind)
	require.Nil(t, got.Edges[1].Evidence)

	var buf bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&buf, got))
	require.NotContains(t, buf.String(), "MARKER_ALL_LIC_")
	decoded, err := downstream.ReadIdentity(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, got, decoded)
}

func TestProject_NoLawEdgesEmptyLawBasis(t *testing.T) {
	conn := openSchemaDB(t, 2)
	ctx := context.Background()
	insertReleaseRow(t, conn, "20990102", 2, 1, 1, 1)
	//nolint:misspell // Database column name.
	_, err := conn.Exec(ctx, `
 INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-alpha','Invented Alpha','Invented Org','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
  VALUES(1,'fw-alpha','1.0','en','free','cc-by-4.0','2099-01-01',1);
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
  VALUES(1,1,1,'A.1','A.1','control','Alpha one','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables)
  VALUES(1,'Orig','Body','{}','{}');
 INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101');
 UPDATE release SET versions_sealed=true;`)
	require.NoError(t, err)

	got, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	require.NotNil(t, got.Header.LawBasis)
	require.Empty(t, got.Header.LawBasis)

	var buf bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&buf, got))
	firstLine := strings.SplitN(buf.String(), "\n", 2)[0]
	require.Contains(t, firstLine, `"law_basis":{}`)
}

func TestProject_LicensedMutationInvariant(t *testing.T) {
	conn := openSchemaDB(t, 2)
	seedFullSchema2(t, conn, syntheticSeedOptions{})

	beforeID, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	var before bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&before, beforeID))

	beforeText := before.String()
	initialMarkers := []string{
		"MARKER_TITLE_G1",
		"MARKER_BODY_G1",
		"MARKER_NOTE_G1",
		"MARKER_TABLE_G1",
		"MARKER_TITLE_G11",
		"MARKER_BODY_G11",
		"MARKER_NOTE_G11",
		"MARKER_TABLE_G11",
		"MARKER_DEPENDENT_EVIDENCE",
		"MARKER_LIC_EDGE_EVIDENCE",
		"MARKER_EMPTY_DEP_LIC_ENDPOINT",
		"MARKER_ABSENT_ENDPOINT_EVIDENCE",
		"MARKER_UNRESOLVED_PRESENT_FREE_EVIDENCE",
	}
	for _, marker := range initialMarkers {
		require.NotContains(t, beforeText, marker)
	}

	ctx := context.Background()
	_, err = conn.Exec(ctx, `
 UPDATE control_text
 SET title_original='MUTATED_TITLE_'||control_id::text,
     body=repeat('MUTATED_BODY_',50),
     notes=ARRAY['MUTATED_NOTE_A','MUTATED_NOTE_B'],
     tables=ARRAY['MUTATED_TABLE_1','MUTATED_TABLE_2']
 WHERE control_id IN (SELECT c.id FROM control c JOIN framework_version v ON v.id=c.version_id WHERE v.access='licensed');
 UPDATE mapping_evidence
 SET evidence='MUTATED_EVIDENCE_'||mapping_id::text||repeat('X',100)
 WHERE mapping_id IN (SELECT id FROM control_mapping WHERE source IN ('invented-dep','invented-empty-dep-lic','invented-unresolved','invented-unresolved-present'));
 DELETE FROM mapping_evidence
 WHERE mapping_id = (SELECT id FROM control_mapping WHERE source = 'invented-lic-dep');
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
 SELECT id, kind, 'MARKER_INSERTED_PRIVATE_EVIDENCE', ARRAY[from_version_id], NULL
 FROM control_mapping WHERE source = 'invented-lic-no-ev';`)
	require.NoError(t, err)

	afterID, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	var after bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&after, afterID))

	require.Equal(t, before.Bytes(), after.Bytes())
	afterText := after.String()
	for _, marker := range []string{"MUTATED_TITLE_", "MUTATED_BODY_", "MUTATED_NOTE_", "MUTATED_TABLE_", "MUTATED_EVIDENCE_", "MARKER_INSERTED_PRIVATE_EVIDENCE"} {
		require.NotContains(t, afterText, marker)
	}
}

func TestProject_RevokingFreeAccess(t *testing.T) {
	connFree := openSchemaDB(t, 2)
	seedFullSchema2(t, connFree, syntheticSeedOptions{alpha2Access: downstream.AccessFree})

	connRevoked := openSchemaDB(t, 2)
	seedFullSchema2(t, connRevoked, syntheticSeedOptions{alpha2Access: downstream.AccessLicensed})

	beforeID, err := projectReadOnly(t, connFree, "20990102")
	require.NoError(t, err)
	afterID, err := projectReadOnly(t, connRevoked, "20990102")
	require.NoError(t, err)

	for _, c := range afterID.Controls {
		if c.ID.Code == "fw-alpha" && c.ID.Version == "2.0" {
			require.Nil(t, c.Text, "revoked control %s must omit text", c.ID.Citation)
		}
		if c.ID.Code == "fw-alpha" && c.ID.Version == "1.0" {
			require.NotNil(t, c.Text, "remaining free control %s must keep text", c.ID.Citation)
		}
	}

	var sawLawQuote bool
	for _, e := range afterID.Edges {
		if e.EdgeKind == downstream.EdgeControlLaw {
			require.NotNil(t, e.Evidence)
			require.Equal(t, "Verified Vietnamese law quote.", *e.Evidence)
			sawLawQuote = true
			continue
		}
		touchesAlpha2 := (e.From.Code == "fw-alpha" && e.From.Version == "2.0") ||
			(e.To.Control != nil && e.To.Control.Code == "fw-alpha" && e.To.Control.Version == "2.0")
		if touchesAlpha2 {
			require.Nil(t, e.Evidence, "non-law edge touching revoked version must omit evidence")
		}
	}
	require.True(t, sawLawQuote)

	var beforeBytes bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&beforeBytes, beforeID))
	var afterBytes bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&afterBytes, afterID))
	for _, stripped := range []string{"Orig A.1 v2", "Body A.1 v2", "Public within-version note", "Public cross-version note"} {
		require.Contains(t, beforeBytes.String(), stripped)
		require.NotContains(t, afterBytes.String(), stripped)
	}
}

func TestProject_RowIDAndInsertionOrderIndependent(t *testing.T) {
	connForward := openSchemaDB(t, 2)
	seedFullSchema2(t, connForward, syntheticSeedOptions{reverseIDs: false})

	connReverse := openSchemaDB(t, 2)
	seedFullSchema2(t, connReverse, syntheticSeedOptions{reverseIDs: true})

	idA, err := projectReadOnly(t, connForward, "20990102")
	require.NoError(t, err)
	idB, err := projectReadOnly(t, connReverse, "20990102")
	require.NoError(t, err)
	require.Equal(t, idA, idB)

	var bufA, bufB bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&bufA, idA))
	require.NoError(t, downstream.WriteIdentity(&bufB, idB))
	require.Equal(t, bufA.Bytes(), bufB.Bytes())
}

func TestProject_RefusesInvalidDatabases(t *testing.T) {
	t.Run("wrong rel", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		seedFullSchema2(t, conn, syntheticSeedOptions{})
		_, err := projectReadOnly(t, conn, "20990103")
		require.Error(t, err)
		require.NotContains(t, err.Error(), "20990102")
		require.NotContains(t, err.Error(), "20990103")
	})

	t.Run("schema version 1", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		seedFullSchema2(t, conn, syntheticSeedOptions{})
		_, err := conn.Exec(context.Background(), `
 ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
 UPDATE release SET schema_version=1;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 1);`)
		require.NoError(t, err)
		_, err = projectReadOnly(t, conn, "20990102")
		require.EqualError(t, err, "unsupported schema version")
	})

	t.Run("schema 2 tables missing evidence provenance", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		ctx := context.Background()
		insertReleaseRow(t, conn, "20990102", 2, 0, 0, 0)
		_, err := conn.Exec(ctx, `
 ALTER TABLE mapping_evidence DROP COLUMN text_source;
 UPDATE release SET versions_sealed=true;`)
		require.NoError(t, err)
		_, err = projectReadOnly(t, conn, "20990102")
		require.Error(t, err)
	})

	t.Run("missing release row", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		_, err := projectReadOnly(t, conn, "20990102")
		require.Error(t, err)
	})

	t.Run("unsealed release", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		insertReleaseRow(t, conn, "20990102", 2, 0, 0, 0)
		_, err := projectReadOnly(t, conn, "20990102")
		require.Error(t, err)
	})

	t.Run("unknown access value", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		ctx := context.Background()
		insertReleaseRow(t, conn, "20990102", 2, 1, 1, 0)
		//nolint:misspell // Database column name.
		_, err := conn.Exec(ctx, `
 ALTER TABLE framework_version DROP CONSTRAINT framework_version_access_check;
 INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-alpha','Alpha','Org','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
  VALUES(1,'fw-alpha','1.0','en','MARKER_UNKNOWN_ACCESS','cc-by-4.0','2099-01-01',1);
 UPDATE release SET versions_sealed=true;`)
		require.NoError(t, err)
		_, err = projectReadOnly(t, conn, "20990102")
		require.Error(t, err)
		require.NotContains(t, err.Error(), "MARKER_UNKNOWN_ACCESS")
	})

	for _, badDate := range []string{"infinity", "0001-01-01 BC", "10000-01-01"} {
		t.Run(fmt.Sprintf("invalid release date %s", badDate), func(t *testing.T) {
			conn := openSchemaDB(t, 2)
			ctx := context.Background()
			insertReleaseRow(t, conn, "20990102", 2, 1, 1, 0)
			_, err := conn.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-alpha','Alpha','Org','{}')`)
			require.NoError(t, err)
			//nolint:misspell // Database column name.
			_, err = conn.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
 VALUES(1,'fw-alpha','1.0','en','free','cc-by-4.0',$1::date,1)`, badDate)
			require.NoError(t, err)
			_, err = conn.Exec(ctx, `UPDATE release SET versions_sealed=true`)
			require.NoError(t, err)
			_, err = projectReadOnly(t, conn, "20990102")
			require.Error(t, err)
			require.NotContains(t, err.Error(), badDate)
		})
	}

	t.Run("free control missing control_text", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		ctx := context.Background()
		insertReleaseRow(t, conn, "20990102", 2, 1, 1, 1)
		//nolint:misspell // Database column name.
		_, err := conn.Exec(ctx, `
 INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-alpha','Alpha','Org','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
  VALUES(1,'fw-alpha','1.0','en','free','cc-by-4.0','2099-01-01',1);
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
  VALUES(1,1,1,'A.1','A.1','control','Alpha one','active');
 UPDATE release SET versions_sealed=true;`)
		require.NoError(t, err)
		_, err = projectReadOnly(t, conn, "20990102")
		require.Error(t, err)
	})

	t.Run("control_law edge missing evidence", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		ctx := context.Background()
		insertReleaseRow(t, conn, "20990102", 2, 1, 1, 1)
		//nolint:misspell // Database column name.
		_, err := conn.Exec(ctx, `
 INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-gamma','Gamma','Org','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
  VALUES(1,'fw-gamma','1.0','en','licensed','proprietary','2099-01-01',1);
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
  VALUES(1,1,1,'G.1','G.1','control','Gamma one','active');
 INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101');
 UPDATE release SET versions_sealed=true;
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
  VALUES(1,'control_law','fw-gamma','1.0','G.1','vn','vn:vbpl:1','dieu-5','related','reviewed-knowledge',1,true);`)
		require.NoError(t, err)
		_, err = projectReadOnly(t, conn, "20990102")
		require.Error(t, err)
	})

	t.Run("control_law edge with non-reviewed source", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		ctx := context.Background()
		insertReleaseRow(t, conn, "20990102", 2, 1, 1, 1)
		//nolint:misspell // Database column name.
		_, err := conn.Exec(ctx, `
 INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-gamma','Gamma','Org','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
  VALUES(1,'fw-gamma','1.0','en','licensed','proprietary','2099-01-01',1);
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
  VALUES(1,1,1,'G.1','G.1','control','Gamma one','active');
 INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101');
 UPDATE release SET versions_sealed=true;
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
  VALUES(1,'control_law','fw-gamma','1.0','G.1','vn','vn:vbpl:1','dieu-5','related','invented-law-source',1,true);
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
  VALUES(1,'control_law','MARKER_BAD_LAW_SOURCE_EVIDENCE','{}',NULL);`)
		require.NoError(t, err)
		got, err := projectReadOnly(t, conn, "20990102")
		require.Error(t, err)
		require.Equal(t, downstream.Identity{}, got)
		require.NotContains(t, err.Error(), "MARKER_BAD_LAW_SOURCE_EVIDENCE")
	})

	t.Run("canceled context propagates", func(t *testing.T) {
		conn := openSchemaDB(t, 2)
		seedFullSchema2(t, conn, syntheticSeedOptions{})
		ctx := context.Background()
		tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(context.Background()) }()

		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()
		_, err = downstream.Project(canceledCtx, tx, "20990102")
		require.True(t, errors.Is(err, context.Canceled))
	})
}

func TestProject_RecipeReader(t *testing.T) {
	conn := openSchemaDB(t, 2)
	seedFullSchema2(t, conn, syntheticSeedOptions{})
	testfixture.CheckRecipeReader(t, false, func(t *testing.T, set testfixture.RecipeSet, step string, version int) error {
		testfixture.StoreRecipes(t, conn, set, step, version)
		_, err := projectReadOnly(t, conn, "20990102")
		return err
	})
}

func TestProject_SchemaThreeWithAndWithoutBlocksIsUnchanged(t *testing.T) {
	ctx := context.Background()
	conn := openSchemaDB(t, 2)
	seedFullSchema2(t, conn, syntheticSeedOptions{})
	want, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	encode := func(id downstream.Identity) []byte {
		var out bytes.Buffer
		require.NoError(t, downstream.WriteIdentity(&out, id))
		return out.Bytes()
	}
	snapshot, parsed := rowfixture.SchemaThreeSteps(parse.Default())
	_, err = conn.Exec(ctx, rowfixture.SchemaThree)
	require.NoError(t, err)
	_, err = projectReadOnly(t, conn, "20990102")
	require.Error(t, err)
	_, err = conn.Exec(ctx, `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2`, snapshot, parsed)
	require.NoError(t, err)
	unmarked, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	require.Equal(t, encode(want), encode(unmarked))
	_, err = conn.Exec(ctx, rowfixture.MarkBodies)
	require.NoError(t, err)
	marked, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	require.Equal(t, encode(want), encode(marked))
	require.NotContains(t, string(encode(marked)), "blocks")
	_, err = conn.Exec(ctx, `ALTER TABLE control_text DROP COLUMN body_blocks`)
	require.NoError(t, err)
	_, err = projectReadOnly(t, conn, "20990102")
	require.EqualError(t, err, "verify schema version")
}

func TestProject_RefusesSchemaThreeTablesLabeledTwo(t *testing.T) {
	conn := openSchemaDB(t, 2)
	seedFullSchema2(t, conn, syntheticSeedOptions{})
	_, err := projectReadOnly(t, conn, "20990102")
	require.NoError(t, err)
	_, err = conn.Exec(t.Context(), `ALTER TABLE control_text ADD COLUMN body_blocks jsonb CONSTRAINT control_text_body_blocks_check CHECK (jsonb_typeof(body_blocks) = 'array')`)
	require.NoError(t, err)
	_, err = projectReadOnly(t, conn, "20990102")
	require.EqualError(t, err, "verify schema version")
}
