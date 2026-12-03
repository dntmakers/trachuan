//go:build integration

package serve

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func seedTypedProofOperations(changed bool) func(context.Context, *pgx.Conn) error {
	return func(ctx context.Context, conn *pgx.Conn) error {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		for i := 1; i <= 150; i++ {
			source := fmt.Sprintf("invented-paged-%03d-", i) + strings.Repeat("source", 20)
			if _, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','2','A-1','fw-beta','1','A-1','related',$2,2,3,true)`, 100+i, source); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(300,'cross_version','fw-gamma','1','A-1','fw-beta','1','A-1','related','invented-gamma-owned',4,3,true)`); err != nil {
			return err
		}
		sharedTerm := "quartz"
		if changed {
			sharedTerm = "nebula"
		}
		if _, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES
 (6,'cross_version',$1,ARRAY[2,4]::bigint[],NULL),
 (300,'cross_version','Invented gamma private evidence.',ARRAY[4]::bigint[],NULL)`, "Invented "+sharedTerm+" shared alpha-gamma evidence."); err != nil {
			return err
		}
		if changed {
			if _, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES
 (1,'within_version','Invented concealed within evidence.',ARRAY[2]::bigint[],NULL)`); err != nil {
				return err
			}
		}
		detail := "1"
		if changed {
			detail = "20"
		}
		if _, err = tx.Exec(ctx, `UPDATE source_file SET text_complete=$1 WHERE version_id=2`, !changed); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO quality_gap(kind,class,version_id,subject,detail,blocks) VALUES
 ('knowledge_stale','public',2,'invented-entry-1','1:2',false),
 ('text_incomplete','text',2,'A-1',$1,false),
 ('text_incomplete','text',4,'A-1','7',false)`, detail); err != nil {
			return err
		}
		if changed {
			if _, err = tx.Exec(ctx, `INSERT INTO quality_gap(kind,class,version_id,subject,detail,blocks) VALUES
 ('chunk_omission','text',2,'A-1','1',false)`); err != nil {
				return err
			}
		}
		return tx.Commit(ctx)
	}
}

func TestTypedLinksProof_OperationsInvariantAndProjectionTraces(t *testing.T) {
	a, traceA := buildSchemaTwoFixtureWith(t, false, seedTypedProofOperations(false))
	b, traceB := buildSchemaTwoFixtureWith(t, true, seedTypedProofOperations(true))
	ctx := context.Background()

	for _, tc := range []struct {
		name          string
		caller        Caller
		gammaReadable bool
		gammaWithheld bool
		betaReadable  bool
		betaWithheld  bool
		alphaWithheld bool
	}{
		{"empty", Caller{}, false, true, false, true, true},
		{"reduced", fakeCaller(), false, true, true, false, true},
		{"mixed", fakeCaller("fw-gamma"), true, false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := operationTwin{a, b, traceA, traceB, tc.caller}

			assertTypedProofSearch(t, pair)
			assertTypedProofStatus(t, pair, tc.gammaReadable, tc.betaReadable)
			assertTypedProofGaps(t, pair, tc.gammaReadable)
			assertTypedProofMappings(t, pair, tc.gammaReadable)
			assertTypedProofRead(t, pair, tc.alphaWithheld, tc.betaWithheld, tc.gammaWithheld, tc.gammaReadable)
		})
	}

	t.Run("mixed caller differs from reduced on gamma evidence and text gap", func(t *testing.T) {
		reduced := fakeCaller()
		mixed := fakeCaller("fw-gamma")

		redMap, err := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-gamma:1#A-1", Limit: 50}, reduced)
		require.NoError(t, err)
		mixMap, err := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-gamma:1#A-1", Limit: 50}, mixed)
		require.NoError(t, err)
		require.NotEqual(t, operationBytes(t, redMap, nil), operationBytes(t, mixMap, nil))
		require.NotContains(t, string(operationBytes(t, redMap, nil)), "Invented gamma private evidence.")
		require.Contains(t, string(operationBytes(t, mixMap, nil)), "Invented gamma private evidence.")
		require.NotContains(t, string(operationBytes(t, mixMap, nil)), "shared alpha-gamma evidence")

		redGaps, err := a.QualityGaps(ctx, GapsRequest{Kind: "text_incomplete"}, reduced)
		require.NoError(t, err)
		mixGaps, err := a.QualityGaps(ctx, GapsRequest{Kind: "text_incomplete"}, mixed)
		require.NoError(t, err)
		require.NotEqual(t, operationBytes(t, redGaps, nil), operationBytes(t, mixGaps, nil))
		require.Empty(t, redGaps.Gaps)
		require.Len(t, mixGaps.Gaps, 1)
		require.Equal(t, "fw:fw-gamma:1", mixGaps.Gaps[0].Version)
		require.Equal(t, "7", mixGaps.Gaps[0].Detail)

		redRead, err := a.Read(ctx, ReadRequest{Items: []ReadItem{{Handle: "fw:fw-gamma:1#A-1"}}}, reduced)
		require.NoError(t, err)
		mixRead, err := a.Read(ctx, ReadRequest{Items: []ReadItem{{Handle: "fw:fw-gamma:1#A-1"}}}, mixed)
		require.NoError(t, err)
		require.NotEqual(t, operationBytes(t, redRead, nil), operationBytes(t, mixRead, nil))
		require.True(t, redRead.Items[0].Units[0].Head.TextWithheld)
		require.False(t, mixRead.Items[0].Units[0].Head.TextWithheld)
	})

	t.Run("entitled positive control", func(t *testing.T) {
		alphaOnly := fakeCaller("fw-alpha")
		full := fakeCaller("fw-alpha", "fw-gamma")

		traceA.reset()
		traceB.reset()
		sa, ea := a.Search(ctx, Request{Query: "quartz", Limit: 50}, alphaOnly)
		sb, eb := b.Search(ctx, Request{Query: "quartz", Limit: 50}, alphaOnly)
		require.NoError(t, ea)
		require.NoError(t, eb)
		require.NotEqual(t, operationBytes(t, sa, ea), operationBytes(t, sb, eb))
		traceA.assertSearchScan(t, a.project(alphaOnly))
		traceB.assertSearchScan(t, b.project(alphaOnly))

		traceA.reset()
		traceB.reset()
		sta, ea := a.CorpusStatus(ctx, StatusRequest{}, alphaOnly)
		stb, eb := b.CorpusStatus(ctx, StatusRequest{}, alphaOnly)
		require.NoError(t, ea)
		require.NoError(t, eb)
		require.NotEqual(t, sta.Versions["fw:fw-alpha:2"].Sources, stb.Versions["fw:fw-alpha:2"].Sources)
		traceA.assertProjection(t, a.project(alphaOnly).readable)
		traceB.assertProjection(t, b.project(alphaOnly).readable)

		traceA.reset()
		traceB.reset()
		ga, ea := a.QualityGaps(ctx, GapsRequest{Versions: []string{"fw:fw-alpha:2"}, Kind: "text_incomplete"}, alphaOnly)
		gb, eb := b.QualityGaps(ctx, GapsRequest{Versions: []string{"fw:fw-alpha:2"}, Kind: "text_incomplete"}, alphaOnly)
		require.NoError(t, ea)
		require.NoError(t, eb)
		require.Len(t, ga.Gaps, 1)
		require.Len(t, gb.Gaps, 1)
		require.Equal(t, "1", ga.Gaps[0].Detail)
		require.Equal(t, "20", gb.Gaps[0].Detail)
		traceA.assertProjection(t, a.project(alphaOnly).readable)
		traceB.assertProjection(t, b.project(alphaOnly).readable)

		traceA.reset()
		traceB.reset()
		ma, ea := a.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 200}, alphaOnly)
		mb, eb := b.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 200}, alphaOnly)
		require.NoError(t, ea)
		require.NoError(t, eb)
		require.NotEqual(t, operationBytes(t, ma, ea), operationBytes(t, mb, eb))
		evAlphaA := mappingEvidenceBySource(ma.Edges)
		evAlphaB := mappingEvidenceBySource(mb.Edges)
		require.Contains(t, evAlphaA["invented-cross-eq"], "quartz")
		require.Contains(t, evAlphaB["invented-cross-eq"], "nebula")
		require.Empty(t, evAlphaA["invented-cross-sub"])
		require.Equal(t, "Invented concealed evidence appears.", evAlphaB["invented-cross-sub"])
		require.Empty(t, evAlphaA["invented-within-moved"])
		require.Equal(t, "Invented concealed within evidence.", evAlphaB["invented-within-moved"])
		require.Empty(t, evAlphaA["invented-cross-sup"])
		require.Empty(t, evAlphaB["invented-cross-sup"])
		traceA.assertProjection(t, a.project(alphaOnly).readable)
		traceB.assertProjection(t, b.project(alphaOnly).readable)

		unequalA, ea := a.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1", Limit: 200}, alphaOnly)
		unequalB, eb := b.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1", Limit: 200}, alphaOnly)
		require.NoError(t, ea)
		require.NoError(t, eb)
		require.Contains(t, mappingEvidenceBySource(unequalA.Edges)["invented-cross-eq"], "quartz")
		require.Contains(t, mappingEvidenceBySource(unequalB.Edges)["invented-cross-eq"], "nebula")
		require.Equal(t, "Invented concealed evidence appears.", mappingEvidenceBySource(unequalB.Edges)["invented-cross-sub"])

		equalA, ea := a.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2", Limit: 50}, alphaOnly)
		equalB, eb := b.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2", Limit: 50}, alphaOnly)
		require.NoError(t, ea)
		require.NoError(t, eb)
		require.Empty(t, mappingEvidenceBySource(equalA.Edges)["invented-within-moved"])
		require.Equal(t, "Invented concealed within evidence.", mappingEvidenceBySource(equalB.Edges)["invented-within-moved"])

		sharedPairA, ea := a.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-gamma:1", Limit: 50}, full)
		sharedPairB, eb := b.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-gamma:1", Limit: 50}, full)
		require.NoError(t, ea)
		require.NoError(t, eb)
		require.Equal(t, "Invented quartz shared alpha-gamma evidence.", mappingEvidenceBySource(sharedPairA.Edges)["invented-cross-sup"])
		require.Equal(t, "Invented nebula shared alpha-gamma evidence.", mappingEvidenceBySource(sharedPairB.Edges)["invented-cross-sup"])

		readEvAlphaA, pagesAlphaA := collectAllReadMappingEvidence(t, a, traceA, "fw:fw-alpha:2#A-1", alphaOnly)
		readEvAlphaB, pagesAlphaB := collectAllReadMappingEvidence(t, b, traceB, "fw:fw-alpha:2#A-1", alphaOnly)
		require.Greater(t, pagesAlphaA, 1)
		require.Greater(t, pagesAlphaB, 1)
		require.Contains(t, readEvAlphaA["invented-cross-eq"], "quartz")
		require.Contains(t, readEvAlphaB["invented-cross-eq"], "nebula")
		require.Empty(t, readEvAlphaA["invented-cross-sub"])
		require.Equal(t, "Invented concealed evidence appears.", readEvAlphaB["invented-cross-sub"])
		require.Empty(t, readEvAlphaA["invented-within-moved"])
		require.Equal(t, "Invented concealed within evidence.", readEvAlphaB["invented-within-moved"])
		require.Empty(t, readEvAlphaA["invented-cross-sup"])
		require.Empty(t, readEvAlphaB["invented-cross-sup"])

		readEvFullA, pagesFullA := collectAllReadMappingEvidence(t, a, traceA, "fw:fw-alpha:2#A-1", full)
		readEvFullB, pagesFullB := collectAllReadMappingEvidence(t, b, traceB, "fw:fw-alpha:2#A-1", full)
		require.Greater(t, pagesFullA, 1)
		require.Greater(t, pagesFullB, 1)
		require.Equal(t, "Invented quartz shared alpha-gamma evidence.", readEvFullA["invented-cross-sup"])
		require.Equal(t, "Invented nebula shared alpha-gamma evidence.", readEvFullB["invented-cross-sup"])
	})

	t.Run("synthetic release bytes and latency", func(t *testing.T) {
		e, _ := buildSchemaTwoFixtureWith(t, false, seedSyntheticReleaseShape)
		logSyntheticBytesAndLatency(t, e)
	})
}

func mappingEvidenceBySource(edges []MappingEdge) map[string]string {
	out := make(map[string]string, len(edges))
	for _, edge := range edges {
		out[edge.Source] = edge.Evidence
	}
	return out
}

func collectAllReadMappingEvidence(t *testing.T, e *Engine, trace *queryTrace, handle string, caller Caller) (map[string]string, int) {
	t.Helper()
	ctx := context.Background()
	req := ReadRequest{Items: []ReadItem{{Handle: handle}}}
	evidence := map[string]string{}
	pages := 0
	for {
		require.Less(t, pages, 40)
		pages++
		trace.reset()
		res, err := e.Read(ctx, req, caller)
		require.NoError(t, err)
		trace.assertProjection(t, e.project(caller).readable)
		require.Len(t, res.Items, 1)
		item := res.Items[0]
		require.Empty(t, item.Error)
		if pages == 1 {
			require.False(t, item.Units[0].Head.TextWithheld)
		}
		for _, unit := range item.Units {
			if unit.Kind == "mapping" && unit.Edge != nil {
				evidence[unit.Edge.Source] += unit.Edge.Evidence
			}
		}
		if item.Next == "" {
			require.True(t, item.Complete)
			return evidence, pages
		}
		require.False(t, item.Complete)
		req.Items = []ReadItem{{Next: item.Next}}
	}
}

func assertTypedProofSearch(t *testing.T, pair operationTwin) {
	t.Helper()
	ctx := context.Background()
	queries := []Request{
		{Query: "quartz", Limit: 4},
		{Query: "nebula", Limit: 2},
		{Query: "FW-ALPHA A-1", Limit: 1},
		{Query: "quartz", Limit: 2, Filters: map[string][]string{"versions": {"fw:fw-alpha:2", "fw:fw-gamma:1"}}},
	}
	for _, baseReq := range queries {
		req := baseReq
		for page := 0; ; page++ {
			require.Less(t, page, 20)
			pair.reset()
			ra, ea := pair.a.Search(ctx, req, pair.caller)
			rb, eb := pair.b.Search(ctx, req, pair.caller)
			pair.compare(t, ra, rb, ea, eb)
			require.NoError(t, ea)
			if len(ra.Hits) == 0 || ra.Hits[0].Lookup == nil {
				pair.traceA.assertSearchScan(t, pair.a.project(pair.caller))
				pair.traceB.assertSearchScan(t, pair.b.project(pair.caller))
			}
			for _, hit := range ra.Hits {
				if hit.Handle == "fw:fw-alpha:2#A-1" {
					require.Equal(t, 161, hit.Mappings)
				}
				if hit.Handle == "fw:fw-beta:1#A-1" {
					require.Equal(t, 156, hit.Mappings)
				}
			}
			if ra.NextCursor == "" {
				break
			}
			req.Cursor = ra.NextCursor
		}
	}
}

func assertTypedProofStatus(t *testing.T, pair operationTwin, gammaReadable, betaReadable bool) {
	t.Helper()
	pair.reset()
	sa, ea := pair.a.CorpusStatus(context.Background(), StatusRequest{}, pair.caller)
	sb, eb := pair.b.CorpusStatus(context.Background(), StatusRequest{}, pair.caller)
	pair.compare(t, sa, sb, ea, eb)
	require.NoError(t, ea)
	require.Equal(t, Counts{Controls: 16, EdgesResolved: 166, EdgesUnresolved: 2}, sa.Totals)
	require.Equal(t, 162, sa.Versions["fw:fw-alpha:2"].EdgesResolved)
	require.Equal(t, 2, sa.Versions["fw:fw-alpha:2"].EdgesUnresolved)
	require.False(t, sa.Versions["fw:fw-alpha:2"].Readable)
	require.Empty(t, sa.Versions["fw:fw-alpha:2"].Sources)
	require.Equal(t, gammaReadable, sa.Versions["fw:fw-gamma:1"].Readable)
	require.Equal(t, betaReadable, sa.Versions["fw:fw-beta:1"].Readable)
	if gammaReadable {
		require.NotEmpty(t, sa.Versions["fw:fw-gamma:1"].Sources)
	} else {
		require.Empty(t, sa.Versions["fw:fw-gamma:1"].Sources)
	}
}

func assertTypedProofGaps(t *testing.T, pair operationTwin, gammaReadable bool) {
	t.Helper()
	ctx := context.Background()
	wantAll := 1
	wantText := 0
	if gammaReadable {
		wantAll = 2
		wantText = 1
	}
	for _, tc := range []struct {
		req  GapsRequest
		want int
	}{
		{GapsRequest{}, wantAll},
		{GapsRequest{Kind: "knowledge_stale"}, 1},
		{GapsRequest{Versions: []string{"fw:fw-alpha:2"}}, 1},
		{GapsRequest{Kind: "text_incomplete"}, wantText},
	} {
		pair.reset()
		ga, ea := pair.a.QualityGaps(ctx, tc.req, pair.caller)
		gb, eb := pair.b.QualityGaps(ctx, tc.req, pair.caller)
		pair.compare(t, ga, gb, ea, eb)
		require.NoError(t, ea)
		require.Len(t, ga.Gaps, tc.want)
		for _, g := range ga.Gaps {
			if g.Kind == "knowledge_stale" {
				require.Equal(t, "1:2", g.Detail)
			} else {
				require.True(t, gammaReadable)
				require.Equal(t, "text_incomplete", g.Kind)
				require.Equal(t, "fw:fw-gamma:1", g.Version)
				require.Equal(t, "7", g.Detail)
			}
		}
	}
}

func assertTypedProofMappings(t *testing.T, pair operationTwin, gammaReadable bool) {
	t.Helper()
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		req       MappingsRequest
		wantCount int
		wantPages int
		wantKinds []string
	}{
		{
			name:      "handle outgoing and incoming paged",
			req:       MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 50},
			wantCount: 161,
			wantPages: 4,
			wantKinds: []string{"within_version", "cross_version", "control_law"},
		},
		{
			name:      "handle reverse incidence paged",
			req:       MappingsRequest{Handle: "fw:fw-beta:1#A-1", Limit: 50},
			wantCount: 156,
			wantPages: 4,
			wantKinds: []string{"cross_version", "control_law"},
		},
		{
			name:      "handle gamma incoming shared and outgoing owned",
			req:       MappingsRequest{Handle: "fw:fw-gamma:1#A-1", Limit: 50},
			wantCount: 2,
			wantPages: 1,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "unequal pair paged",
			req:       MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1", Limit: 50},
			wantCount: 154,
			wantPages: 4,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "unequal pair shared alpha-gamma",
			req:       MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-gamma:1", Limit: 50},
			wantCount: 1,
			wantPages: 1,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "equal pair paged",
			req:       MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2", Limit: 2},
			wantCount: 5,
			wantPages: 3,
			wantKinds: []string{"within_version"},
		},
	} {
		req := tc.req
		pages := 0
		var collected []MappingEdge
		for {
			require.Less(t, pages, 20)
			pages++
			pair.reset()
			ma, ea := pair.a.Mappings(ctx, req, pair.caller)
			mb, eb := pair.b.Mappings(ctx, req, pair.caller)
			pair.compare(t, ma, mb, ea, eb)
			require.NoError(t, ea, tc.name)
			collected = append(collected, ma.Edges...)
			if ma.NextCursor == "" {
				break
			}
			req.Cursor = ma.NextCursor
		}
		require.Equal(t, tc.wantCount, len(collected), tc.name)
		require.Equal(t, tc.wantPages, pages, tc.name)
		seenKinds := map[string]bool{}
		for _, edge := range collected {
			seenKinds[edge.Kind] = true
			switch {
			case edge.Kind == "control_law":
				require.NotEmpty(t, edge.Evidence, tc.name)
				require.Equal(t, "20990101", edge.To.Release, tc.name)
			case edge.Source == "invented-gamma-owned":
				if gammaReadable {
					require.Equal(t, "Invented gamma private evidence.", edge.Evidence, tc.name)
				} else {
					require.Empty(t, edge.Evidence, tc.name)
				}
			default:
				require.Empty(t, edge.Evidence, tc.name)
				require.Nil(t, edge.EvidenceTruncated, tc.name)
			}
		}
		for _, wantKind := range tc.wantKinds {
			require.True(t, seenKinds[wantKind], "%s missing kind %s", tc.name, wantKind)
		}
		require.Len(t, seenKinds, len(tc.wantKinds), tc.name)
	}
}

func assertTypedProofRead(t *testing.T, pair operationTwin, alphaWithheld, betaWithheld, gammaWithheld, gammaReadable bool) {
	t.Helper()
	ctx := context.Background()
	req := ReadRequest{Items: []ReadItem{
		{Handle: "fw:fw-alpha:2#A-1"},
		{Handle: "fw:fw-beta:1#A-1"},
		{Handle: "fw:fw-gamma:1#A-1"},
	}}
	chains := map[string][]ReadUnit{}
	pages := map[string]int{}
	for page := 0; ; page++ {
		require.Less(t, page, 30)
		pair.reset()
		ra, ea := pair.a.Read(ctx, req, pair.caller)
		rb, eb := pair.b.Read(ctx, req, pair.caller)
		pair.compare(t, ra, rb, ea, eb)
		require.NoError(t, ea)
		var next []ReadItem
		for _, item := range ra.Items {
			require.Empty(t, item.Error)
			chains[item.Handle] = append(chains[item.Handle], item.Units...)
			pages[item.Handle]++
			if item.Next != "" {
				require.False(t, item.Complete)
				next = append(next, ReadItem{Next: item.Next})
			} else {
				require.True(t, item.Complete)
			}
		}
		if len(next) == 0 {
			break
		}
		req.Items = next
	}
	require.Greater(t, pages["fw:fw-alpha:2#A-1"], 1)
	require.Equal(t, alphaWithheld, chains["fw:fw-alpha:2#A-1"][0].Head.TextWithheld)
	require.Equal(t, betaWithheld, chains["fw:fw-beta:1#A-1"][0].Head.TextWithheld)
	require.Equal(t, gammaWithheld, chains["fw:fw-gamma:1#A-1"][0].Head.TextWithheld)
	alphaKinds := map[string]int{}
	for _, u := range chains["fw:fw-alpha:2#A-1"] {
		if u.Kind == "mapping" {
			alphaKinds[u.Edge.Kind]++
			if u.Edge.Kind == "control_law" {
				require.NotEmpty(t, u.Edge.Evidence)
			} else {
				require.Empty(t, u.Edge.Evidence)
			}
		}
	}
	require.Equal(t, 2, alphaKinds["within_version"])
	require.Equal(t, 157, alphaKinds["cross_version"])
	require.Equal(t, 2, alphaKinds["control_law"])

	gammaSawOwned := false
	gammaSawShared := false
	for _, u := range chains["fw:fw-gamma:1#A-1"] {
		if u.Kind == "mapping" {
			switch u.Edge.Source {
			case "invented-gamma-owned":
				gammaSawOwned = true
				if gammaReadable {
					require.Equal(t, "Invented gamma private evidence.", u.Edge.Evidence)
				} else {
					require.Empty(t, u.Edge.Evidence)
				}
			case "invented-cross-sup":
				gammaSawShared = true
				require.Empty(t, u.Edge.Evidence)
			}
		}
	}
	require.True(t, gammaSawOwned)
	require.True(t, gammaSawShared)
}

func seedSyntheticReleaseShape(ctx context.Context, conn *pgx.Conn) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	id := 1000
	for i := 0; i < 400; i++ {
		id++
		if _, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'within_version','fw-alpha','2','A-1','fw-alpha','2','A-2','related',$2,2,2,true)`, id, fmt.Sprintf("synth-within-%04d", i)); err != nil {
			return err
		}
	}
	for i := 0; i < 600; i++ {
		id++
		if _, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','2','A-1','fw-beta','1','A-1','related',$2,2,3,true)`, id, fmt.Sprintf("synth-cross-%04d", i)); err != nil {
			return err
		}
		if i < 200 {
			if _, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
 VALUES($1,'cross_version',$2,ARRAY[2]::bigint[],NULL)`, id, fmt.Sprintf("Synthetic licensed mapping note %04d.", i)); err != nil {
				return err
			}
		}
	}
	for i := 0; i < 200; i++ {
		id++
		if _, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES($1,'control_law','fw-alpha','2','A-1','vn','vn:vbpl:invented-1',$2,'related','reviewed-knowledge',2,true)`, id, fmt.Sprintf("dieu-%d", 100+i)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
 VALUES($1,'control_law',$2,'{}'::bigint[],NULL)`, id, fmt.Sprintf("Synthetic verified law quote %04d.", i)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func percentileDuration(samples []time.Duration, p int) time.Duration {
	ordered := slices.Clone(samples)
	slices.Sort(ordered)
	idx := (len(ordered)*p + 99) / 100
	if idx > 0 {
		idx--
	}
	if idx >= len(ordered) {
		idx = len(ordered) - 1
	}
	return ordered[idx]
}

func logSyntheticBytesAndLatency(t *testing.T, e *Engine) {
	t.Helper()
	ctx := context.Background()
	rows, err := e.db.Query(ctx, `SELECT c.relname,pg_relation_size(c.oid),pg_indexes_size(c.oid),pg_total_relation_size(c.oid)
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN ('control_mapping','mapping_evidence','mapping_law_basis')
 ORDER BY 1`)
	require.NoError(t, err)
	tableTotal := map[string]int64{}
	for rows.Next() {
		var name string
		var tableBytes, indexBytes, totalBytes int64
		require.NoError(t, rows.Scan(&name, &tableBytes, &indexBytes, &totalBytes))
		tableTotal[name] = totalBytes
		t.Logf("synthetic table=%s table_bytes=%d index_bytes=%d total_bytes=%d", name, tableBytes, indexBytes, totalBytes)
	}
	require.NoError(t, rows.Err())
	rows.Close()
	require.Positive(t, tableTotal["control_mapping"])
	require.Positive(t, tableTotal["mapping_evidence"])

	idxRows, err := e.db.Query(ctx, `SELECT indexrelname,pg_relation_size(indexrelid)
 FROM pg_stat_user_indexes
 WHERE schemaname='public' AND relname IN ('control_mapping','mapping_evidence','mapping_law_basis')
 ORDER BY 1`)
	require.NoError(t, err)
	for idxRows.Next() {
		var indexName string
		var indexBytes int64
		require.NoError(t, idxRows.Scan(&indexName, &indexBytes))
		t.Logf("synthetic index=%s bytes=%d", indexName, indexBytes)
	}
	require.NoError(t, idxRows.Err())
	idxRows.Close()

	caller := fakeCaller("fw-alpha")
	measure := func(label string, fn func() error) {
		require.NoError(t, fn())
		const iterations = 25
		samples := make([]time.Duration, 0, iterations)
		for range iterations {
			start := time.Now()
			require.NoError(t, fn())
			samples = append(samples, time.Since(start))
		}
		t.Logf("synthetic op=%s iterations=%d p50=%s p95=%s", label, iterations, percentileDuration(samples, 50), percentileDuration(samples, 95))
	}

	measure("Read/handle", func() error {
		_, callErr := e.Read(ctx, ReadRequest{Items: []ReadItem{{Handle: "fw:fw-alpha:2#A-1"}}}, caller)
		return callErr
	})
	measure("Mappings/handle", func() error {
		_, callErr := e.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 50}, caller)
		return callErr
	})
	measure("Mappings/unequal_pair", func() error {
		_, callErr := e.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1", Limit: 50}, caller)
		return callErr
	})
	measure("Mappings/equal_pair", func() error {
		_, callErr := e.Mappings(ctx, MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2", Limit: 50}, caller)
		return callErr
	})
}
