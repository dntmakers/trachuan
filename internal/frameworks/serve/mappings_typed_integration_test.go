//go:build integration

package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/testframeworks"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func buildSchemaTwoFixture(t *testing.T, changed bool) (*Engine, *queryTrace) {
	t.Helper()
	ctx := context.Background()
	template := testpg.NewBuilder(t)
	admin, base, err := testpg.OpenAdministrator(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(ctx)) })
	name, runKey, err := testpg.CreateCorpus(ctx, admin, fmt.Sprintf("%s/%t", t.Name(), changed))
	require.NoError(t, err)
	frameworkName := strings.Replace(name, "corpus_vn_", "frameworks_", 1)
	require.True(t, testpg.DropCorpusDatabase(t, admin, name, runKey))
	require.NoError(t, execFixture(ctx, admin, "CREATE DATABASE "+pgx.Identifier{frameworkName}.Sanitize()+" TEMPLATE "+pgx.Identifier{template.Template}.Sanitize()))
	require.NoError(t, execFixture(ctx, admin, "COMMENT ON DATABASE "+pgx.Identifier{frameworkName}.Sanitize()+" IS '{\"run_key\":\""+runKey+"\"}'"))
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, admin, frameworkName, runKey) })
	base.Path = "/" + frameworkName
	conn, err := pgx.Connect(ctx, base.String())
	require.NoError(t, err)
	root := t.TempDir()
	fixtureSources(t, root, changed)
	var progress bytes.Buffer
	err = build.RunWithOptions(ctx, "20990101", &progress, syntheticEmbedder{}, fixtureDatabase{conn: conn, changed: changed}, testframeworks.RunOptions(), openFixtureCalibration)
	require.NoError(t, err)
	require.NoError(t, populateSchemaTwoEdges(ctx, conn, changed))
	require.NoError(t, execFixture(ctx, conn, `ANALYZE control_mapping, mapping_law_basis, mapping_evidence`))
	require.NoError(t, schema.CheckSchema(ctx, conn, 2))
	classes := readRelationClasses(t, conn)
	require.NoError(t, conn.Close(ctx))
	config, err := pgxpool.ParseConfig(base.String())
	require.NoError(t, err)
	trace := &queryTrace{classes: classes}
	config.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	engine, err := Open(context.WithValue(ctx, openingTraceKey{}, true), pool, syntheticQuery{}, Options{CursorKey: []byte(strings.Repeat("s", 32))})
	require.NoError(t, err)
	trace.assertProjection(t, nil)
	trace.reset()
	return engine, trace
}

func populateSchemaTwoEdges(ctx context.Context, conn *pgx.Conn, changed bool) error {
	tablesSQL, err := schema.TablesSQL(2, 1024)
	if err != nil {
		return err
	}
	execSQL, err := schema.ExecutableSQL(2)
	if err != nil {
		return err
	}
	idxSQL, err := schema.IndexesSQL(2)
	if err != nil {
		return err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	upgrade := `DROP TABLE mapping_evidence, control_mapping;
 ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected'));
 ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
 UPDATE release SET schema_version=2;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2);`
	for _, stmt := range []string{upgrade, tablesSQL, execSQL, idxSQL} {
		if _, err = tx.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101')`); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) VALUES
 (1,'within_version','fw-alpha','2','A-1','fw-alpha','2','A-2','moved-to','invented-within-moved',2,2,true),
 (2,'within_version','fw-alpha','2','A-2','fw-alpha','2','A-3','incorporated-into','invented-within-inc',2,2,true),
 (3,'within_version','fw-alpha','2','A-3','fw-alpha','2','A-1','related','invented-within-rel',2,2,true),
 (4,'cross_version','fw-alpha','2','A-1','fw-beta','1','A-1','equivalent','invented-cross-eq',2,3,true),
 (5,'cross_version','fw-alpha','2','A-1','fw-beta','1','A-2','subset','invented-cross-sub',2,3,true),
 (6,'cross_version','fw-alpha','2','A-1','fw-gamma','1','A-1','superset','invented-cross-sup',2,4,true),
 (7,'cross_version','fw-alpha','2','A-1','fw-delta','1','X-1','intersects','invented-cross-unresolved',2,NULL,false),
 (8,'cross_version','fw-alpha','2','A-1','zz-other','1','Z-1','related','invented-cross-zz',2,NULL,false),
 (9,'cross_version','fw-beta','1','A-1','fw-alpha','2','A-1','related','invented-reverse',3,2,true),
 (10,'cross_version','fw-alpha','1','A-1','fw-alpha','2','A-1','equivalent','invented-earlier-from',1,2,true),
 (14,'within_version','fw-alpha','2','A-2','fw-alpha','2','A-3','related','invented-within-same-ends-a',2,2,true),
 (15,'within_version','fw-alpha','2','A-2','fw-alpha','2','A-3','related','invented-within-same-ends-b',2,2,true),
 (16,'cross_version','fw-alpha','2','A-2','fw-beta','1','A-1','related','invented-cross-a2-a',2,3,true),
 (17,'cross_version','fw-alpha','2','A-2','fw-beta','1','A-1','related','invented-cross-a2-b',2,3,true)`)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved) VALUES
 (11,'control_law','fw-alpha','2','A-1','vn','vn:vbpl:invented-1','dieu-5','related','reviewed-knowledge',2,true),
 (12,'control_law','fw-alpha','2','A-1','vn','vn:vbpl:invented-1','dieu-6','related','reviewed-knowledge',2,true),
 (13,'control_law','fw-beta','1','A-1','vn','vn:vbpl:invented-2','dieu-10/khoan-1','related','reviewed-knowledge',3,true)`)
	if err != nil {
		return err
	}
	term, repeats := "quartz", 120
	if changed {
		term, repeats = "nebula", 300
	}
	_, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES
 (4,'cross_version',$1,ARRAY[2]::bigint[],NULL),
 (11,'control_law','Invented law quote for licensed control.','{}'::bigint[],NULL),
 (12,'control_law','Invented second law quote.','{}'::bigint[],NULL),
 (13,'control_law','Invented law quote for free control.','{}'::bigint[],NULL)`, strings.Repeat("Invented "+term+" evidence. ", repeats))
	if err != nil {
		return err
	}
	if changed {
		_, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES
 (5,'cross_version','Invented concealed evidence appears.',ARRAY[2]::bigint[],NULL)`)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func TestTypedEdges_OrderShapeSelectorsRelationsPagingReadCountsAndInvariant(t *testing.T) {
	a, traceA := buildSchemaTwoFixture(t, false)
	b, traceB := buildSchemaTwoFixture(t, true)
	ctx := context.Background()
	reduced := fakeCaller()
	entitled := fakeCaller("fw-alpha")

	wantAlphaOrder := []struct {
		kind, relation, source string
		resolved               bool
	}{
		{"cross_version", "equivalent", "invented-earlier-from", true},
		{"within_version", "moved-to", "invented-within-moved", true},
		{"cross_version", "equivalent", "invented-cross-eq", true},
		{"cross_version", "subset", "invented-cross-sub", true},
		{"cross_version", "intersects", "invented-cross-unresolved", false},
		{"cross_version", "superset", "invented-cross-sup", true},
		{"cross_version", "related", "invented-cross-zz", false},
		{"control_law", "related", "reviewed-knowledge", true},
		{"control_law", "related", "reviewed-knowledge", true},
		{"within_version", "related", "invented-within-rel", true},
		{"cross_version", "related", "invented-reverse", true},
	}

	t.Run("handle order shape and limit 1 paging", func(t *testing.T) {
		var collected []MappingEdge
		cursor := ""
		for page := 0; ; page++ {
			require.Less(t, page, 20)
			traceA.reset()
			res, err := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 1, Cursor: cursor}, reduced)
			require.NoError(t, err)
			traceA.assertProjection(t, a.project(reduced).readable)
			require.Len(t, res.Edges, 1)
			collected = append(collected, res.Edges[0])
			if res.NextCursor == "" {
				break
			}
			cursor = res.NextCursor
		}
		require.Len(t, collected, len(wantAlphaOrder))
		for i, want := range wantAlphaOrder {
			edge := collected[i]
			require.Equal(t, want.kind, edge.Kind, i)
			require.Equal(t, want.relation, edge.Relation, i)
			require.Equal(t, want.source, edge.Source, i)
			require.Equal(t, want.resolved, edge.Resolved, i)
		}
		require.Equal(t, "zz-other", collected[6].To.Code)
		require.Equal(t, "dieu-5", collected[7].To.Anchor)
		require.Equal(t, "dieu-6", collected[8].To.Anchor)
		require.Equal(t, "Invented law quote for licensed control.", collected[7].Evidence)
		require.Equal(t, "Invented second law quote.", collected[8].Evidence)
		require.Empty(t, collected[2].Evidence)
		require.Empty(t, collected[3].Evidence)

		rawLaw, err := json.Marshal(collected[7])
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(rawLaw, &decoded))
		require.Equal(t, "control_law", decoded["kind"])
		require.Equal(t, map[string]any{"country": "vn", "key": "vn:vbpl:invented-1", "anchor": "dieu-5", "release": "20990101"}, decoded["to"])
		fromObj := decoded["from"].(map[string]any)
		for _, forbidden := range []string{"country", "key", "anchor", "release", "code"} {
			require.NotContains(t, fromObj, forbidden)
		}

		rawUnresolved, err := json.Marshal(collected[4])
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(rawUnresolved, &decoded))
		require.Equal(t, "cross_version", decoded["kind"])
		require.Equal(t, map[string]any{"code": "fw-delta", "citation": "X-1", "version": "1"}, decoded["to"])
	})

	t.Run("equal and unequal pairs exclude law edges", func(t *testing.T) {
		same, err := a.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2"}, reduced)
		require.NoError(t, err)
		require.Len(t, same.Edges, 5)
		for _, edge := range same.Edges {
			require.Equal(t, "within_version", edge.Kind)
			require.Empty(t, edge.To.Country)
		}
		require.Equal(t, []string{
			"invented-within-moved",
			"invented-within-inc",
			"invented-within-same-ends-a",
			"invented-within-same-ends-b",
			"invented-within-rel",
		}, []string{same.Edges[0].Source, same.Edges[1].Source, same.Edges[2].Source, same.Edges[3].Source, same.Edges[4].Source})

		forward, err := a.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1"}, reduced)
		require.NoError(t, err)
		require.Len(t, forward.Edges, 4)
		for _, edge := range forward.Edges {
			require.Equal(t, "cross_version", edge.Kind)
			require.Equal(t, "fw:fw-alpha:2", edge.From.Version)
			require.Equal(t, "fw:fw-beta:1", edge.To.Version)
		}
		require.Equal(t, []string{
			"invented-cross-eq",
			"invented-cross-sub",
			"invented-cross-a2-a",
			"invented-cross-a2-b",
		}, []string{forward.Edges[0].Source, forward.Edges[1].Source, forward.Edges[2].Source, forward.Edges[3].Source})

		reverse, err := a.Mappings(ctx, MappingsRequest{From: "fw:fw-beta:1", To: "fw:fw-alpha:2"}, reduced)
		require.NoError(t, err)
		require.Len(t, reverse.Edges, 1)
		require.Equal(t, "invented-reverse", reverse.Edges[0].Source)

		freePair, err := a.Mappings(ctx, MappingsRequest{From: "fw:fw-beta:1", To: "fw:fw-beta:1"}, reduced)
		require.NoError(t, err)
		require.Empty(t, freePair.Edges)
	})

	t.Run("pair limit 1 paging matches unpaged order", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			req  MappingsRequest
			want int
		}{
			{"equal pair", MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2"}, 5},
			{"unequal pair", MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1"}, 4},
		} {
			t.Run(tc.name, func(t *testing.T) {
				unpaged, err := a.Mappings(ctx, tc.req, reduced)
				require.NoError(t, err)
				require.Len(t, unpaged.Edges, tc.want)
				require.Empty(t, unpaged.NextCursor)

				var paged []MappingEdge
				req := tc.req
				req.Limit = 1
				for page := 0; ; page++ {
					require.Less(t, page, 20)
					traceA.reset()
					res, pageErr := a.Mappings(ctx, req, reduced)
					require.NoError(t, pageErr)
					traceA.assertProjection(t, a.project(reduced).readable)
					require.Len(t, res.Edges, 1)
					paged = append(paged, res.Edges[0])
					if res.NextCursor == "" {
						break
					}
					req.Cursor = res.NextCursor
				}
				require.Equal(t, unpaged.Edges, paged)
			})
		}
	})

	t.Run("all seven relations filter and unknown fails", func(t *testing.T) {
		for _, tc := range []struct {
			req      MappingsRequest
			relation string
			want     int
		}{
			{MappingsRequest{Handle: "fw:fw-alpha:2#A-1"}, "equivalent", 2},
			{MappingsRequest{Handle: "fw:fw-alpha:2#A-1"}, "subset", 1},
			{MappingsRequest{Handle: "fw:fw-alpha:2#A-1"}, "superset", 1},
			{MappingsRequest{Handle: "fw:fw-alpha:2#A-1"}, "intersects", 1},
			{MappingsRequest{Handle: "fw:fw-alpha:2#A-1"}, "related", 5},
			{MappingsRequest{Handle: "fw:fw-alpha:2#A-1"}, "moved-to", 1},
			{MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2"}, "incorporated-into", 1},
		} {
			tc.req.Relations = []string{tc.relation}
			res, err := a.Mappings(ctx, tc.req, reduced)
			require.NoError(t, err, tc.relation)
			require.Len(t, res.Edges, tc.want, tc.relation)
			for _, edge := range res.Edges {
				require.Equal(t, tc.relation, edge.Relation)
			}
		}
		_, err := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Relations: []string{"bogus"}}, reduced)
		require.ErrorIs(t, err, ErrInvalidRequest)
		_, err = a.Mappings(ctx, MappingsRequest{Handle: "vn:vbpl:invented-1#dieu-5"}, reduced)
		require.ErrorIs(t, err, ErrInvalidHandle)
	})

	t.Run("cursor bindings and malformed keys", func(t *testing.T) {
		first, err := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 1}, reduced)
		require.NoError(t, err)
		require.NotEmpty(t, first.NextCursor)
		for _, bad := range []MappingsRequest{
			{Handle: "fw:fw-beta:1#A-1", Limit: 1, Cursor: first.NextCursor},
			{From: "fw:fw-alpha:2", To: "fw:fw-beta:1", Limit: 1, Cursor: first.NextCursor},
			{Handle: "fw:fw-alpha:2#A-1", Limit: 1, Relations: []string{"related"}, Cursor: first.NextCursor},
			{Handle: "fw:fw-alpha:2#A-1", Limit: 2, Cursor: first.NextCursor},
		} {
			_, err = a.Mappings(ctx, bad, reduced)
			require.ErrorIs(t, err, ErrInvalidRequest)
		}
		c, err := a.unpackContinuation(first.NextCursor)
		require.NoError(t, err)
		require.Len(t, c.Key, 9)
		c.Key = c.Key[:8]
		_, err = a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 1, Cursor: a.encodeContinuation(c)}, reduced)
		require.ErrorIs(t, err, ErrInvalidRequest)
		c, _ = a.unpackContinuation(first.NextCursor)
		c.Key[3] = "invalid_target"
		_, err = a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 1, Cursor: a.encodeContinuation(c)}, reduced)
		require.ErrorIs(t, err, ErrInvalidRequest)
	})

	t.Run("read mapping units match mappings order and shape", func(t *testing.T) {
		for _, handle := range []string{"fw:fw-alpha:2#A-1", "fw:fw-beta:1#A-1"} {
			mapped, err := a.Mappings(ctx, MappingsRequest{Handle: handle, Limit: 200}, reduced)
			require.NoError(t, err)
			units := readAll(t, a, handle, reduced)
			var readEdges []MappingEdge
			for _, u := range units {
				if u.Kind == "mapping" {
					readEdges = append(readEdges, *u.Edge)
				}
			}
			require.Equal(t, mapped.Edges, readEdges, handle)
		}
		versionUnits := readAll(t, a, "fw:fw-alpha:2", reduced)
		for _, u := range versionUnits {
			require.NotEqual(t, "mapping", u.Kind)
		}
	})

	t.Run("hit counts and status counts include all three kinds", func(t *testing.T) {
		status, err := a.CorpusStatus(ctx, StatusRequest{}, reduced)
		require.NoError(t, err)
		require.Equal(t, Counts{Controls: 16, EdgesResolved: 15, EdgesUnresolved: 2}, status.Totals)
		require.Equal(t, 1, status.Versions["fw:fw-alpha:1"].EdgesResolved)
		require.Equal(t, 0, status.Versions["fw:fw-alpha:1"].EdgesUnresolved)
		require.Equal(t, 12, status.Versions["fw:fw-alpha:2"].EdgesResolved)
		require.Equal(t, 2, status.Versions["fw:fw-alpha:2"].EdgesUnresolved)
		require.Equal(t, 2, status.Versions["fw:fw-beta:1"].EdgesResolved)
		require.Equal(t, 0, status.Versions["fw:fw-beta:1"].EdgesUnresolved)

		wantMappings := map[string]int{
			"fw:fw-alpha:1#A-1": 1,
			"fw:fw-alpha:2#A-1": 11,
			"fw:fw-alpha:2#A-2": 6,
			"fw:fw-alpha:2#A-3": 4,
			"fw:fw-beta:1#A-1":  5,
			"fw:fw-beta:1#A-2":  1,
			"fw:fw-gamma:1#A-1": 1,
		}
		search, err := a.Search(ctx, Request{Query: "quartz", Limit: 50}, reduced)
		require.NoError(t, err)
		found := map[string]int{}
		for _, hit := range search.Hits {
			found[hit.Handle] = hit.Mappings
		}
		for handle, want := range wantMappings {
			require.Equal(t, want, found[handle], handle)
		}
	})

	t.Run("invariant for reduced caller and positive control for entitled caller", func(t *testing.T) {
		pair := operationTwin{a, b, traceA, traceB, reduced}
		pair.reset()
		sa, ea := a.CorpusStatus(ctx, StatusRequest{}, reduced)
		sb, eb := b.CorpusStatus(ctx, StatusRequest{}, reduced)
		pair.compare(t, sa, sb, ea, eb)

		cursor := ""
		for page := 0; ; page++ {
			require.Less(t, page, 20)
			pair.reset()
			ma, ema := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 2, Cursor: cursor}, reduced)
			mb, emb := b.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 2, Cursor: cursor}, reduced)
			pair.compare(t, ma, mb, ema, emb)
			require.NoError(t, ema)
			if ma.NextCursor == "" {
				break
			}
			cursor = ma.NextCursor
		}

		readReq := ReadRequest{Items: []ReadItem{{Handle: "fw:fw-alpha:2#A-1"}, {Handle: "fw:fw-beta:1#A-1"}}}
		pair.reset()
		ra, ea := a.Read(ctx, readReq, reduced)
		rb, eb := b.Read(ctx, readReq, reduced)
		pair.compare(t, ra, rb, ea, eb)
		require.NoError(t, ea)

		entA, err := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 50}, entitled)
		require.NoError(t, err)
		entB, err := b.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 50}, entitled)
		require.NoError(t, err)
		require.NotEmpty(t, entA.Edges[2].Evidence)
		require.NotNil(t, entA.Edges[2].EvidenceTruncated)
		require.Empty(t, entA.Edges[3].Evidence)
		require.Equal(t, "Invented concealed evidence appears.", entB.Edges[3].Evidence)
		require.Equal(t, "Invented law quote for licensed control.", entA.Edges[7].Evidence)
	})

	t.Run("schema 2 queries use indexes", func(t *testing.T) {
		tx, err := a.db.Begin(ctx)
		require.NoError(t, err)
		defer func() { require.NoError(t, tx.Rollback(ctx)) }()
		_, err = tx.Exec(ctx, transactionSettingsSQL)
		require.NoError(t, err)
		for _, tc := range []struct {
			name, sql           string
			wantIndexes         []string
			wantKeysetIndexCond bool
			args                []any
		}{
			{
				name:        "handle first page",
				sql:         mappingsHandleSQLV2,
				wantIndexes: []string{"control_mapping_from", "control_mapping_to"},
				args:        []any{"fw-alpha", "2", "A-1", []string{}, false, "", "", "", false, "", "", "", "", "", 2},
			},
			{
				name:                "handle after cursor",
				sql:                 mappingsHandleSQLV2,
				wantIndexes:         []string{"control_mapping_from", "control_mapping_to"},
				wantKeysetIndexCond: true,
				args:                []any{"fw-alpha", "2", "A-1", []string{}, true, "fw-alpha", "2", "A-1", false, "fw-beta", "1", "A-1", "equivalent", "invented-cross-eq", 2},
			},
			{
				name:        "pair first page",
				sql:         mappingsPairSQLV2,
				wantIndexes: []string{"control_mapping_version_pair"},
				args:        []any{"fw-alpha", "2", "fw-alpha", "2", []string{}, false, "", "", "", "", 2},
			},
			{
				name:                "pair after cursor",
				sql:                 mappingsPairSQLV2,
				wantIndexes:         []string{"control_mapping_version_pair"},
				wantKeysetIndexCond: true,
				args:                []any{"fw-alpha", "2", "fw-beta", "1", []string{}, true, "A-1", "A-2", "subset", "invented-cross-sub", 2},
			},
		} {
			rows, qErr := tx.Query(ctx, "EXPLAIN "+tc.sql, tc.args...)
			require.NoError(t, qErr, tc.name)
			var lines []string
			for rows.Next() {
				var line string
				require.NoError(t, rows.Scan(&line))
				lines = append(lines, line)
			}
			require.NoError(t, rows.Err())
			rows.Close()
			plan := strings.Join(lines, "\n")
			for _, idx := range tc.wantIndexes {
				require.Contains(t, plan, idx, tc.name+": "+plan)
			}
			if tc.wantKeysetIndexCond {
				foundKeyset := false
				for _, line := range lines {
					if strings.Contains(line, "Index Cond:") && strings.Contains(line, "ROW(") && strings.Contains(line, "> ROW(") {
						foundKeyset = true
						break
					}
				}
				require.True(t, foundKeyset, tc.name+": "+plan)
			}
			require.NotContains(t, plan, "Seq Scan on control_mapping", tc.name+": "+plan)
		}
	})
}

func TestSchemaOne_ServesCrossVersionKind(t *testing.T) {
	e, trace := buildOperationsFixture(t, false)
	ctx := context.Background()
	caller := fakeCaller()
	res, err := e.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 5}, caller)
	require.NoError(t, err)
	trace.assertProjection(t, e.project(caller).readable)
	require.Len(t, res.Edges, 5)
	for _, edge := range res.Edges {
		require.Equal(t, "cross_version", edge.Kind)
		require.Empty(t, edge.To.Country)
	}
	pair, err := e.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1", Limit: 2}, caller)
	require.NoError(t, err)
	require.Len(t, pair.Edges, 2)
	for _, edge := range pair.Edges {
		require.Equal(t, "cross_version", edge.Kind)
	}
	same, err := e.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2"}, caller)
	require.NoError(t, err)
	require.Empty(t, same.Edges)
}
