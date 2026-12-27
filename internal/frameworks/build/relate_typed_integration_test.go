//go:build integration

package build

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestRelate_AllThreeKindsEndToEndPostgreSQL(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	lawQuote := "synthetic verified Vietnamese law quote"
	target := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")
	staleTarget := defaultLawTarget("vn:vbpl:2", "dieu-1", "Prefix stale target quote suffix.")
	staleTarget.Document.BaselineServed = true

	env := setupTypedRelateEnv(t, typedRelateConfig{
		reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
		knowledgeYAML: syntheticKnowledgeEntryYAML("law-link-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, target) +
			syntheticKnowledgeEntryYAML("law-link-stale", "vn:vbpl:2", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "stale target quote", cisSHA, staleTarget),
		lawTargets: []lawinput.ProjectedTarget{target, staleTarget},
	})
	runStepsUpTo(t, env, []string{"snapshot", "parse", "relate", "chunk", "embed"})

	frozen, err := readSnapshotParseInputs(env.base, parse.Default())
	require.NoError(t, err)
	frozen.ocr = &fakeCapture{}
	d, err := readDatabaseInputs(env.base, frozen)
	require.NoError(t, err)
	require.Len(t, d.edges, 5)
	require.Len(t, d.lawReleases, 1)

	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, env.base, "20990101", d, fakeEmbedder{}))
	require.NoError(t, schema.CheckSchema(ctx, conn, buildSchemaVersion))

	var lawBasisRel string
	require.NoError(t, conn.QueryRow(ctx, `SELECT rel FROM mapping_law_basis WHERE country='vn'`).Scan(&lawBasisRel))
	require.Equal(t, "20990101", lawBasisRel)

	var isoVersionID int64
	require.NoError(t, conn.QueryRow(ctx, `SELECT id FROM framework_version WHERE framework_code='iso27001' AND version='2022'`).Scan(&isoVersionID))

	strPtr := func(s string) *string { return &s }

	type mappingRow struct {
		id                            int
		kind                          string
		fromCode, fromVer, fromCit    string
		toCode, toVer, toCit          *string
		lawCountry, lawKey, lawAnchor *string
		relation, source              string
		hasFromID, hasToID            bool
		resolved                      bool
	}
	mRows, err := conn.Query(ctx, `SELECT id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id IS NOT NULL,to_version_id IS NOT NULL,resolved FROM control_mapping ORDER BY id`)
	require.NoError(t, err)
	var gotMappings []mappingRow
	for mRows.Next() {
		var r mappingRow
		require.NoError(t, mRows.Scan(&r.id, &r.kind, &r.fromCode, &r.fromVer, &r.fromCit, &r.toCode, &r.toVer, &r.toCit, &r.lawCountry, &r.lawKey, &r.lawAnchor, &r.relation, &r.source, &r.hasFromID, &r.hasToID, &r.resolved))
		gotMappings = append(gotMappings, r)
	}
	require.NoError(t, mRows.Err())
	mRows.Close()
	require.Equal(t, []mappingRow{
		{
			id: 1, kind: "cross_version",
			fromCode: "ciscontrols", fromVer: "v8.1", fromCit: "CIS-1",
			toCode: strPtr("iso27001"), toVer: strPtr("2022"), toCit: strPtr("A.5.2"),
			relation: "equivalent", source: "cis-v8.1-mappings",
			hasFromID: true, hasToID: true, resolved: true,
		},
		{
			id: 2, kind: "control_law",
			fromCode: "ciscontrols", fromVer: "v8.1", fromCit: "CIS-1",
			lawCountry: strPtr("vn"), lawKey: strPtr("vn:vbpl:1"), lawAnchor: strPtr("dieu-5"),
			relation: "related", source: "reviewed-knowledge",
			hasFromID: true, hasToID: false, resolved: true,
		},
		{
			id: 3, kind: "cross_version",
			fromCode: "nist80053", fromVer: "r5", fromCit: "AC-1",
			toCode: strPtr("iso27001"), toVer: strPtr("2022"), toCit: strPtr("A.5.2"),
			relation: "related", source: "nist-olir",
			hasFromID: true, hasToID: true, resolved: true,
		},
		{
			id: 4, kind: "within_version",
			fromCode: "nist80053", fromVer: "r5", fromCit: "AC-1",
			toCode: strPtr("nist80053"), toVer: strPtr("r5"), toCit: strPtr("AC-2"),
			relation: "moved-to", source: "nist-oscal",
			hasFromID: true, hasToID: true, resolved: true,
		},
		{
			id: 5, kind: "within_version",
			fromCode: "nist80053", fromVer: "r5", fromCit: "AC-1",
			toCode: strPtr("nist80053"), toVer: strPtr("r5"), toCit: strPtr("AC-9"),
			relation: "related", source: "nist-oscal",
			hasFromID: true, hasToID: false, resolved: false,
		},
	}, gotMappings)

	type evidenceRow struct {
		mappingID  int
		kind       string
		evidence   string
		deps       []int64
		textSource *string
	}
	eRows, err := conn.Query(ctx, `SELECT mapping_id,kind,evidence,licensed_version_ids,text_source FROM mapping_evidence ORDER BY mapping_id`)
	require.NoError(t, err)
	var gotEvidence []evidenceRow
	for eRows.Next() {
		var r evidenceRow
		require.NoError(t, eRows.Scan(&r.mappingID, &r.kind, &r.evidence, &r.deps, &r.textSource))
		gotEvidence = append(gotEvidence, r)
	}
	require.NoError(t, eRows.Err())
	eRows.Close()
	require.Equal(t, []evidenceRow{
		{mappingID: 2, kind: "control_law", evidence: lawQuote, deps: []int64{}, textSource: nil},
		{mappingID: 3, kind: "cross_version", evidence: "OLIR workbook note", deps: []int64{isoVersionID}, textSource: nil},
	}, gotEvidence)

	type gapRow struct {
		kind, class, code, version, subject, detail string
		blocks                                      bool
	}
	gRows, err := conn.Query(ctx, `SELECT q.kind,q.class,v.framework_code,v.version,q.subject,q.detail,q.blocks FROM quality_gap q JOIN framework_version v ON v.id=q.version_id ORDER BY q.kind,v.framework_code,v.version,q.subject,q.detail`)
	require.NoError(t, err)
	var gotGaps []gapRow
	for gRows.Next() {
		var r gapRow
		require.NoError(t, gRows.Scan(&r.kind, &r.class, &r.code, &r.version, &r.subject, &r.detail, &r.blocks))
		gotGaps = append(gotGaps, r)
	}
	require.NoError(t, gRows.Err())
	gRows.Close()
	require.Equal(t, []gapRow{
		{kind: "knowledge_stale", class: "public", code: "ciscontrols", version: "v8.1", subject: "law-link-stale", detail: "1:2", blocks: false},
		{kind: "mapping_dropped", class: "public", code: "nist80053", version: "r5", subject: "fw:nist80053:r5", detail: "1", blocks: false},
		{kind: "mapping_unresolved", class: "public", code: "nist80053", version: "r5", subject: "AC-1", detail: "1", blocks: false},
	}, gotGaps)

	require.FileExists(t, filepath.Join(env.base, "relate/knowledge-report.json"))
}

func TestControlMappingSelfCheckMatchesSameNormalizedCitation(t *testing.T) {
	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, schema.ApplyVersion(ctx, conn, 2, 1024))

	validator := businesskey.New()
	pairs := [][2]string{
		{"A-1", "A-1"},
		{"A-1", "a-1"},
		{"AC-01", "AC -01"},
		{"AC 1(a)", "ac1(A)"},
		{"A 1 B", "a1b"},
		{"AC-01", "AC-1"},
		{"A-1", "A-2"},
		{"A-1", "A-1(1)"},
		{"5.2", "A.5.2"},
		{"A.1", "A-1"},
	}
	for i, pair := range pairs {
		fromCit, toCit := pair[0], pair[1]
		require.True(t, validator.Valid("fw-a", "v1", fromCit), fromCit)
		require.True(t, validator.Valid("fw-a", "v1", toCit), toCit)
		same := relate.SameNormalizedCitation(fromCit, toCit)
		_, err := conn.Exec(ctx, `INSERT INTO control_mapping (id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,resolved) VALUES ($1,'within_version','fw-a','v1',$2,'fw-a','v1',$3,'related','nist-oscal',false)`, i+1, fromCit, toCit)
		if same {
			var pgErr *pgconn.PgError
			require.Error(t, err, "pair %q vs %q should be rejected", fromCit, toCit)
			require.True(t, errors.As(err, &pgErr), "pair %q vs %q error %v", fromCit, toCit, err)
			require.Equal(t, "23514", pgErr.Code)
			require.Equal(t, "control_mapping_self_check", pgErr.ConstraintName)
		} else {
			require.NoError(t, err, "pair %q vs %q should be accepted", fromCit, toCit)
		}
	}
}
