//go:build integration

package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func restoreDump(t *testing.T, dumpPath string, target *pgx.Conn) {
	t.Helper()
	config := target.Config()
	cmd := exec.CommandContext(t.Context(), pgClient("pg_restore", "CORPUS_PG_RESTORE"),
		"-h", config.Host, "-p", strconv.Itoa(int(config.Port)), "-U", config.User,
		"-d", config.Database, "--no-owner", "--no-privileges", "--exit-on-error", dumpPath)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+config.Password, "PGOPTIONS=", "PGCONNECT_TIMEOUT=5")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "pg_restore failed: %s", string(out))
}

func typedV3Fixture(t *testing.T) (string, databaseInputs) {
	t.Helper()
	base, d := databaseFixture(t)
	olirBytes := []byte("synthetic olir workbook")
	olirFile := registry.File{
		Path:   "olir.xlsx",
		SHA256: digest(olirBytes),
		Size:   int64(len(olirBytes)),
		Role:   "mapping workbook",
		Format: "xlsx",
		Parser: "nist-olir",
	}
	d.versions[0].Files = append(d.versions[0].Files, olirFile)
	d.lawReleases = []lawRelease{
		{Country: "th", Rel: "20990102", Sequence: 1, ManifestSHA: digest([]byte("th-m")), DumpSHA: digest([]byte("th-d")), DumpSize: 10, SchemaVersion: 9},
		{Country: "vn", Rel: "20990101", Sequence: 2, ManifestSHA: digest([]byte("vn-m")), DumpSHA: digest([]byte("vn-d")), DumpSize: 20, SchemaVersion: 9},
	}

	relateBase := writeRelateArtifact(t, "relate", 6, "edges/3", []string{
		`{"kind":"within_version","from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-alpha","version":"v1","citation":"A-2(1)"},"relation":"moved-to","source":"nist-oscal","resolved":true,"admission":"direct","evidence":{"value":"Vision OCR within note","requires":["fw:fw-alpha:v1"],"text_source":"ocr"}}`,
		`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v1","citation":"A-2"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Corrected OCR workbook note","requires":["fw:fw-alpha:v1"],"text_source":"ocr_agent_corrected"}}`,
		`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v2","citation":"B-9"},"relation":"related","source":"nist-csf-references","resolved":false,"admission":"direct"}`,
		`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Verified Vietnamese law quote.","requires":[],"text_source":null}}`,
	})
	edges, err := readRelateRows(&snapshotParseInputs{}, relateBase)
	require.NoError(t, err)
	d.edges = edges
	staleID := "link-stale-1"
	d.gaps = append(d.gaps, Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &staleID, Count: 1, Detail: "1:3"})
	return base, d
}

func TestDatabase_TypedEdgesV3LoadExportAndDownstream(t *testing.T) {
	base, d := typedV3Fixture(t)
	ctx := context.Background()

	var firstExport []byte
	var dumpConn *pgx.Conn
	for i := range 2 {
		conn := frameworkDB(t)
		require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
		require.NoError(t, schema.CheckSchema(ctx, conn, buildSchemaVersion))
		exported, err := OrderedExport(ctx, conn)
		require.NoError(t, err)
		if firstExport != nil {
			require.True(t, bytes.Equal(firstExport, exported), "ordered exports differ")
		}
		firstExport = exported
		if i == 0 {
			dumpConn = conn
		}
	}

	var tables map[string][]map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(firstExport, &tables))
	require.Len(t, tables["mapping_law_basis"], 2)
	var firstCountry, secondCountry string
	require.NoError(t, json.Unmarshal(tables["mapping_law_basis"][0]["country"], &firstCountry))
	require.NoError(t, json.Unmarshal(tables["mapping_law_basis"][1]["country"], &secondCountry))
	require.Equal(t, []string{"th", "vn"}, []string{firstCountry, secondCountry})

	var basisCount int
	require.NoError(t, dumpConn.QueryRow(ctx, `SELECT count(*) FROM mapping_law_basis`).Scan(&basisCount))
	require.Equal(t, 2, basisCount)

	type edgeRow struct {
		kind                          string
		toCode, toVer, toCit          *string
		lawCountry, lawKey, lawAnchor *string
		relation, source              string
		fromID, toID                  *int64
		resolved                      bool
		evValue                       *string
		evDeps                        []int64
		evTextSource                  *string
	}
	rows, err := dumpConn.Query(ctx, `SELECT m.kind,m.to_code,m.to_version,m.to_citation,m.law_country,m.law_document_key,m.law_anchor,m.relation,m.source,m.from_version_id,m.to_version_id,m.resolved,e.evidence,e.licensed_version_ids,e.text_source FROM control_mapping m LEFT JOIN mapping_evidence e ON e.mapping_id=m.id ORDER BY m.id`)
	require.NoError(t, err)
	var got []edgeRow
	for rows.Next() {
		var r edgeRow
		require.NoError(t, rows.Scan(&r.kind, &r.toCode, &r.toVer, &r.toCit, &r.lawCountry, &r.lawKey, &r.lawAnchor, &r.relation, &r.source, &r.fromID, &r.toID, &r.resolved, &r.evValue, &r.evDeps, &r.evTextSource))
		got = append(got, r)
	}
	require.NoError(t, rows.Err())
	rows.Close()
	require.Len(t, got, 4)

	require.Equal(t, "within_version", got[0].kind)
	require.Equal(t, "moved-to", got[0].relation)
	require.NotNil(t, got[0].toCit)
	require.Equal(t, "A-2(1)", *got[0].toCit)
	require.Nil(t, got[0].lawCountry)
	require.Equal(t, []int64{1}, got[0].evDeps)
	require.NotNil(t, got[0].evTextSource)
	require.Equal(t, "ocr", *got[0].evTextSource)

	require.Equal(t, "cross_version", got[1].kind)
	require.Equal(t, []int64{1}, got[1].evDeps)
	require.NotNil(t, got[1].evTextSource)
	require.Equal(t, "ocr_agent_corrected", *got[1].evTextSource)

	require.Equal(t, "cross_version", got[2].kind)
	require.False(t, got[2].resolved)
	require.Nil(t, got[2].evValue)

	require.Equal(t, "control_law", got[3].kind)
	require.Nil(t, got[3].toCode)
	require.Nil(t, got[3].toID)
	require.NotNil(t, got[3].fromID)
	require.True(t, got[3].resolved)
	require.Equal(t, "vn", *got[3].lawCountry)
	require.Equal(t, "vn:vbpl:1", *got[3].lawKey)
	require.Equal(t, "dieu-5", *got[3].lawAnchor)
	require.NotNil(t, got[3].evValue)
	require.Equal(t, "Verified Vietnamese law quote.", *got[3].evValue)
	require.Empty(t, got[3].evDeps)
	require.Nil(t, got[3].evTextSource)

	var gapDetailValue string
	var gapBlocks bool
	require.NoError(t, dumpConn.QueryRow(ctx, `SELECT detail,blocks FROM quality_gap WHERE kind='knowledge_stale' AND subject='link-stale-1'`).Scan(&gapDetailValue, &gapBlocks))
	require.Equal(t, "1:3", gapDetailValue)
	require.False(t, gapBlocks)
	totals, err := ReadEvaluationGaps(ctx, dumpConn)
	require.NoError(t, err)
	require.Contains(t, totals, GapTotal{Kind: "knowledge_stale", Class: "public", Blocks: false, Count: 1})

	dumpPath := filepath.Join(t.TempDir(), "frameworks.dump")
	require.NoError(t, dumpingDatabase{conn: dumpConn}.Build(ctx, DatabaseRequest{DumpPath: dumpPath}, func(context.Context, *pgx.Conn) error { return nil }))
	restored := frameworkDB(t)
	restoreDump(t, dumpPath, restored)
	require.NoError(t, schema.CheckSchema(ctx, restored, buildSchemaVersion))

	tx, err := restored.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	projected, err := downstream.Project(ctx, tx, "20990101")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"vn": "20990101"}, projected.Header.LawBasis)
	require.Len(t, projected.Edges, 4)
	var foundLaw bool
	for _, e := range projected.Edges {
		if e.EdgeKind == downstream.EdgeControlLaw {
			foundLaw = true
			require.NotNil(t, e.To.Law)
			require.Equal(t, "vn", e.To.Law.Country)
			require.Equal(t, "vn:vbpl:1", e.To.Law.Key)
			require.Equal(t, "dieu-5", e.To.Law.Anchor)
			require.NotNil(t, e.Evidence)
			require.Equal(t, "Verified Vietnamese law quote.", *e.Evidence)
		}
	}
	require.True(t, foundLaw)
}

func TestDatabase_TypedEdgesRefusals(t *testing.T) {
	ctx := context.Background()

	t.Run("unlisted law country", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.lawReleases = d.lawReleases[:1]
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "law basis country not listed")
	})

	t.Run("dependency mismatch", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.edges[1].Evidence.Requires = []string{}
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "evidence dependency mismatch")
	})

	t.Run("unknown evidence source dependencies", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.edges[1].Source = "cis-v8.1-mappings"
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "unknown evidence source dependencies")
	})

	t.Run("reviewed_key edge must not carry evidence", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.edges[1].Admission = "reviewed_key"
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "reviewed_key edge must not carry evidence")
	})

	t.Run("knowledge_stale bad detail", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.gaps[len(d.gaps)-1].Detail = "1:9"
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "invalid knowledge_stale gap detail")
	})

	t.Run("non-knowledge_stale unexpected detail", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.gaps = append(d.gaps, Gap{Kind: "mapping_dropped", Code: "fw-alpha", Version: "v1", Count: 1, Detail: "1:1"})
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "unexpected gap detail")
	})

	t.Run("invalid law basis release", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.lawReleases[0].Rel = "invalid"
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "invalid law basis release")
	})

	t.Run("invalid law basis country", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.lawReleases[0].Country = "TH"
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "invalid law basis release")
	})

	t.Run("duplicate law basis country", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		dup := d.lawReleases[1]
		dup.Rel = "20990103"
		d.lawReleases = append(d.lawReleases, dup)
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "duplicate law basis country")
	})

	t.Run("control_law source control not loaded", func(t *testing.T) {
		base, d := typedV3Fixture(t)
		d.edges[3].From.Citation = "A-999"
		conn := frameworkDB(t)
		err := loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{})
		require.ErrorContains(t, err, "control_law source control not loaded")
	})
}

func TestDatabase_RecipeFourDumpCompatibility(t *testing.T) {
	ctx := context.Background()
	work := fixture(t)
	require.NoError(t, testRun(ctx, "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")

	edgesData := []byte(strings.Join([]string{
		`{"from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-alpha","version":"v1","citation":"A-2(1)"},"relation":"related","source":"nist-oscal","resolved":true}`,
		`{"from":{"code":"fw-alpha","version":"v1","citation":"A-2(1)"},"to":{"code":"fw-beta","version":"v1","citation":"A-2(1)"},"relation":"related","source":"invented","resolved":true}`,
		`{"from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v1","citation":"A-2"},"relation":"related","source":"invented","resolved":true,"evidence":{"value":"Invented licensed evidence","requires":["fw:fw-alpha:v1"]}}`,
		`{"from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v2","citation":"B-9"},"relation":"related","source":"invented","resolved":false}`,
	}, "\n") + "\n")
	relateDir := filepath.Join(base, "relate")
	require.NoError(t, os.WriteFile(filepath.Join(relateDir, "edges.jsonl"), edgesData, 0600))
	require.NoError(t, os.Remove(filepath.Join(relateDir, knowledgeReportOutput)))
	manifestPath := filepath.Join(relateDir, "manifest.json")
	m := readRows[manifest](t, manifestPath)[0]
	require.Equal(t, "relate", m.Recipe.Name)
	m.Recipe = relateRecipeV4()
	outputs, err := outputHashes(relateDir)
	require.NoError(t, err)
	m.Outputs = outputs
	rawManifest, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(manifestPath, rawManifest, 0600))

	d, err := readTestDatabaseInputs(base, parse.Default())
	require.NoError(t, err)

	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
	before, err := OrderedExport(ctx, conn)
	require.NoError(t, err)

	dumpPath := filepath.Join(t.TempDir(), "recipe4.dump")
	require.NoError(t, dumpingDatabase{conn: conn}.Build(ctx, DatabaseRequest{DumpPath: dumpPath}, func(context.Context, *pgx.Conn) error { return nil }))
	restored := frameworkDB(t)
	restoreDump(t, dumpPath, restored)
	require.NoError(t, schema.CheckSchema(ctx, restored, buildSchemaVersion))
	after, err := OrderedExport(ctx, restored)
	require.NoError(t, err)
	require.True(t, bytes.Equal(before, after))

	strPtr := func(s string) *string { return &s }
	i64Ptr := func(n int64) *int64 { return &n }

	type mappingRow struct {
		id                            int
		kind                          string
		fromCode, fromVer, fromCit    string
		toCode, toVer, toCit          *string
		lawCountry, lawKey, lawAnchor *string
		relation, source              string
		fromID, toID                  *int64
		resolved                      bool
	}
	mRows, err := restored.Query(ctx, `SELECT id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,to_version_id,resolved FROM control_mapping ORDER BY id`)
	require.NoError(t, err)
	var gotMappings []mappingRow
	for mRows.Next() {
		var r mappingRow
		require.NoError(t, mRows.Scan(&r.id, &r.kind, &r.fromCode, &r.fromVer, &r.fromCit, &r.toCode, &r.toVer, &r.toCit, &r.lawCountry, &r.lawKey, &r.lawAnchor, &r.relation, &r.source, &r.fromID, &r.toID, &r.resolved))
		gotMappings = append(gotMappings, r)
	}
	require.NoError(t, mRows.Err())
	mRows.Close()
	require.Equal(t, []mappingRow{
		{
			id: 1, kind: "within_version",
			fromCode: "fw-alpha", fromVer: "v1", fromCit: "A-2",
			toCode: strPtr("fw-alpha"), toVer: strPtr("v1"), toCit: strPtr("A-2(1)"),
			relation: "related", source: "nist-oscal",
			fromID: i64Ptr(1), toID: i64Ptr(1), resolved: true,
		},
		{
			id: 2, kind: "cross_version",
			fromCode: "fw-alpha", fromVer: "v1", fromCit: "A-2(1)",
			toCode: strPtr("fw-beta"), toVer: strPtr("v1"), toCit: strPtr("A-2(1)"),
			relation: "related", source: "invented",
			fromID: i64Ptr(1), toID: i64Ptr(2), resolved: true,
		},
		{
			id: 3, kind: "cross_version",
			fromCode: "fw-alpha", fromVer: "v1", fromCit: "A-2",
			toCode: strPtr("fw-beta"), toVer: strPtr("v1"), toCit: strPtr("A-2"),
			relation: "related", source: "invented",
			fromID: i64Ptr(1), toID: i64Ptr(2), resolved: true,
		},
		{
			id: 4, kind: "cross_version",
			fromCode: "fw-alpha", fromVer: "v1", fromCit: "A-2",
			toCode: strPtr("fw-beta"), toVer: strPtr("v2"), toCit: strPtr("B-9"),
			relation: "related", source: "invented",
			fromID: i64Ptr(1), toID: nil, resolved: false,
		},
	}, gotMappings)

	type evidenceRow struct {
		mappingID  int
		kind       string
		evidence   string
		deps       []int64
		textSource *string
	}
	eRows, err := restored.Query(ctx, `SELECT mapping_id,kind,evidence,licensed_version_ids,text_source FROM mapping_evidence ORDER BY mapping_id`)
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
		{
			mappingID:  3,
			kind:       "cross_version",
			evidence:   "Invented licensed evidence",
			deps:       []int64{1},
			textSource: nil,
		},
	}, gotEvidence)

	var lawBasisRows int
	require.NoError(t, restored.QueryRow(ctx, `SELECT count(*) FROM mapping_law_basis`).Scan(&lawBasisRows))
	require.Zero(t, lawBasisRows)
}
