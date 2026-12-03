//go:build integration

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/contracttest"
	"danny.vn/trachuan/apps/server/internal/migrate"
	"danny.vn/trachuan/apps/server/internal/release"
	"danny.vn/trachuan/apps/server/internal/store"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func seedTypedLinksProof(changed bool) func(context.Context, *pgx.Conn) error {
	return func(ctx context.Context, conn *pgx.Conn) error {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, err = tx.Exec(ctx, `INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101')`); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) VALUES
 (301,'within_version','fw-alpha','1','A-1','fw-alpha','1','A-2','moved-to','invented-within-moved',1,1,true),
 (302,'within_version','fw-alpha','1','A-2','fw-alpha','1','A-3','incorporated-into','invented-within-inc',1,1,true),
 (303,'within_version','fw-alpha','1','A-3','fw-alpha','1','A-1','related','invented-within-rev',1,1,true),
 (304,'cross_version','fw-alpha','1','A-1','fw-delta','1','X-1','intersects','invented-cross-unresolved',1,NULL,false),
 (305,'cross_version','fw-beta','1','A-1','fw-alpha','1','A-1','equivalent','invented-cross-reverse-to-alpha',2,1,true),
 (306,'cross_version','fw-gamma','1','A-1','fw-beta','1','A-1','subset','invented-cross-gamma-to-beta',3,2,true),
 (309,'cross_version','fw-alpha','1','A-1','fw-gamma','1','A-1','superset','invented-cross-alpha-gamma',1,3,true)`); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved) VALUES
 (307,'control_law','fw-alpha','1','A-1','vn','vn:invented:1','dieu-1','related','reviewed-knowledge',1,true),
 (308,'control_law','fw-beta','1','A-1','vn','vn:invented:1','dieu-1','related','reviewed-knowledge',2,true)`); err != nil {
			return err
		}
		sharedTerm := "quartz"
		if changed {
			sharedTerm = "nebula"
		}
		if _, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES
 (306,'cross_version','Invented gamma private evidence.',ARRAY[3]::bigint[],NULL),
 (307,'control_law','Văn bản ngân hàng giả lập.','{}'::bigint[],NULL),
 (308,'control_law','Văn bản ngân hàng giả lập.','{}'::bigint[],NULL),
 (309,'cross_version',$1,ARRAY[1,3]::bigint[],NULL)`, "Invented "+sharedTerm+" shared alpha-gamma evidence."); err != nil {
			return err
		}
		if changed {
			if _, err = tx.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES
 (301,'within_version','Invented concealed within evidence.',ARRAY[1]::bigint[],NULL)`); err != nil {
				return err
			}
		}
		return tx.Commit(ctx)
	}
}

func TestFrameworkLinksProof_MCPWebMixedAccessAndLawReleaseSwap(t *testing.T) {
	spec, err := contracttest.Load()
	require.NoError(t, err)
	coverage := contracttest.NewCoverage(spec, []string{"/api/v1/frameworks/mappings", "/api/v1/frameworks/controls/{handle}", "/api/v1/read"})

	left, _, _ := frameworkFixtureWith(t, false, "20990101", seedTypedLinksProof(false))
	right, _, _ := frameworkFixtureWith(t, true, "20990101", seedTypedLinksProof(true))

	for _, tc := range []struct {
		name      string
		scopes    []string
		seesGamma bool
	}{
		{"reduced", nil, false},
		{"mixed", []string{"fw-gamma"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mcpLeft, logsLeft := frameworkTransport(t, left, &frameworkTransportAuth{scopes: tc.scopes})
			mcpRight, logsRight := frameworkTransport(t, right, &frameworkTransportAuth{scopes: tc.scopes})
			webLeft := frameworkWebTransport(left, &frameworkTransportAuth{scopes: tc.scopes})
			webRight := frameworkWebTransport(right, &frameworkTransportAuth{scopes: tc.scopes})

			assertMCPTypedMappingsTwin(t, mcpLeft, mcpRight, tc.seesGamma)
			assertMCPTypedReadTwin(t, mcpLeft, mcpRight, tc.seesGamma)
			assertWebTypedMappingsTwin(t, coverage, webLeft, webRight, tc.seesGamma)
			assertWebTypedReadTwin(t, coverage, webLeft, webRight, tc.seesGamma)

			require.NotContains(t, logsLeft.String(), "quartz")
			require.NotContains(t, logsRight.String(), "nebula")
		})
	}

	t.Run("positive control entitled caller differs across twin DBs", func(t *testing.T) {
		mcpLeft, _ := frameworkTransport(t, left, &frameworkTransportAuth{scopes: []string{"*"}})
		mcpRight, _ := frameworkTransport(t, right, &frameworkTransportAuth{scopes: []string{"*"}})
		webLeft := frameworkWebTransport(left, &frameworkTransportAuth{scopes: []string{"*"}})
		webRight := frameworkWebTransport(right, &frameworkTransportAuth{scopes: []string{"*"}})

		mcpMapA := collectMCPMappingsPages(t, mcpLeft, map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A-1", "limit": 150})
		mcpMapB := collectMCPMappingsPages(t, mcpRight, map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A-1", "limit": 150})
		require.NotEqual(t, mcpMapA.rawPages, mcpMapB.rawPages)
		assertEntitledEvidenceDiff(t, mcpMapA.edges, mcpMapB.edges, "mcp handle")

		mcpUnequalA := collectMCPMappingsPages(t, mcpLeft, map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-beta:1", "limit": 150})
		mcpUnequalB := collectMCPMappingsPages(t, mcpRight, map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-beta:1", "limit": 150})
		require.Equal(t, "Invented quartz private evidence.", edgeEvidenceBySource(mcpUnequalA.edges)["001"+strings.Repeat("invented-source", 10)])
		require.Equal(t, "Invented nebula private evidence.", edgeEvidenceBySource(mcpUnequalB.edges)["001"+strings.Repeat("invented-source", 10)])

		mcpSharedA := collectMCPMappingsPages(t, mcpLeft, map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-gamma:1", "limit": 50})
		mcpSharedB := collectMCPMappingsPages(t, mcpRight, map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-gamma:1", "limit": 50})
		require.Equal(t, "Invented quartz shared alpha-gamma evidence.", edgeEvidenceBySource(mcpSharedA.edges)["invented-cross-alpha-gamma"])
		require.Equal(t, "Invented nebula shared alpha-gamma evidence.", edgeEvidenceBySource(mcpSharedB.edges)["invented-cross-alpha-gamma"])

		mcpEqualA := collectMCPMappingsPages(t, mcpLeft, map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-alpha:1", "limit": 50})
		mcpEqualB := collectMCPMappingsPages(t, mcpRight, map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-alpha:1", "limit": 50})
		require.Empty(t, edgeEvidenceBySource(mcpEqualA.edges)["invented-within-moved"])
		require.Equal(t, "Invented concealed within evidence.", edgeEvidenceBySource(mcpEqualB.edges)["invented-within-moved"])

		mcpReadA := collectMCPReadPages(t, mcpLeft, "fw:fw-alpha:1#A-1")
		mcpReadB := collectMCPReadPages(t, mcpRight, "fw:fw-alpha:1#A-1")
		require.Greater(t, len(mcpReadA.rawPages), 1)
		require.Greater(t, len(mcpReadB.rawPages), 1)
		require.NotEqual(t, mcpReadA.rawPages, mcpReadB.rawPages)
		assertEntitledEvidenceDiff(t, extractMappingEdgesFromUnits(mcpReadA.units), extractMappingEdgesFromUnits(mcpReadB.units), "mcp read")

		webMapA := collectWebMappingsPages(t, coverage, webLeft, url.Values{"handle": {"fw:fw-alpha:1#A-1"}, "limit": {"150"}})
		webMapB := collectWebMappingsPages(t, coverage, webRight, url.Values{"handle": {"fw:fw-alpha:1#A-1"}, "limit": {"150"}})
		require.NotEqual(t, webMapA.rawPages, webMapB.rawPages)
		assertEntitledEvidenceDiff(t, webMapA.edges, webMapB.edges, "web handle")

		webUnequalA := collectWebMappingsPages(t, coverage, webLeft, url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-beta:1"}, "limit": {"150"}})
		webUnequalB := collectWebMappingsPages(t, coverage, webRight, url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-beta:1"}, "limit": {"150"}})
		require.Equal(t, "Invented quartz private evidence.", edgeEvidenceBySource(webUnequalA.edges)["001"+strings.Repeat("invented-source", 10)])
		require.Equal(t, "Invented nebula private evidence.", edgeEvidenceBySource(webUnequalB.edges)["001"+strings.Repeat("invented-source", 10)])

		webSharedA := collectWebMappingsPages(t, coverage, webLeft, url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-gamma:1"}, "limit": {"50"}})
		webSharedB := collectWebMappingsPages(t, coverage, webRight, url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-gamma:1"}, "limit": {"50"}})
		require.Equal(t, "Invented quartz shared alpha-gamma evidence.", edgeEvidenceBySource(webSharedA.edges)["invented-cross-alpha-gamma"])
		require.Equal(t, "Invented nebula shared alpha-gamma evidence.", edgeEvidenceBySource(webSharedB.edges)["invented-cross-alpha-gamma"])

		webEqualA := collectWebMappingsPages(t, coverage, webLeft, url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-alpha:1"}, "limit": {"50"}})
		webEqualB := collectWebMappingsPages(t, coverage, webRight, url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-alpha:1"}, "limit": {"50"}})
		require.Empty(t, edgeEvidenceBySource(webEqualA.edges)["invented-within-moved"])
		require.Equal(t, "Invented concealed within evidence.", edgeEvidenceBySource(webEqualB.edges)["invented-within-moved"])

		webReadA := collectWebReadPages(t, coverage, webLeft, "fw:fw-alpha:1#A-1")
		webReadB := collectWebReadPages(t, coverage, webRight, "fw:fw-alpha:1#A-1")
		require.Greater(t, len(webReadA.rawPages), 1)
		require.Greater(t, len(webReadB.rawPages), 1)
		require.NotEqual(t, webReadA.rawPages, webReadB.rawPages)
		assertEntitledEvidenceDiff(t, extractMappingEdgesFromUnits(webReadA.units), extractMappingEdgesFromUnits(webReadB.units), "web read")
	})

	t.Run("final law release swap via release.Resolver keeps frameworks byte-identical and expires old law pin", func(t *testing.T) {
		ctx := t.Context()
		authURL := testpg.NewDatabase(t)
		require.NoError(t, migrate.Up(ctx, authURL))
		authPool, poolErr := pgxpool.New(ctx, authURL)
		require.NoError(t, poolErr)
		t.Cleanup(authPool.Close)

		_, execErr := authPool.Exec(ctx, `INSERT INTO corpus_release(country,active_db,activated_at,activated_by) VALUES('vn','corpus_vn_20990101',now(),'invented')`)
		require.NoError(t, execErr)

		const oldLawText = "Văn bản ngân hàng giả lập phiên bản cũ."
		const newLawText = "Văn bản ngân hàng giả lập phiên bản mới."
		lawOld := frameworkLawEngineRelease(t, "20990101", oldLawText)
		lawNew := frameworkLawEngineRelease(t, "20990102", newLawText)

		lawResolver := &release.Resolver{
			Auth:  activeStore{queries: store.New(authPool)},
			Clock: time.Now,
			Open: func(_ context.Context, name string) (*retrieval.Engine, func(), error) {
				switch name {
				case "corpus_vn_20990101":
					return lawOld, func() {}, nil
				case "corpus_vn_20990102":
					return lawNew, func() {}, nil
				default:
					return nil, nil, release.ErrExpired
				}
			},
		}
		t.Cleanup(lawResolver.Close)
		lawAdapter := mcpResolver{resolver: lawResolver}

		mcpSession, _ := frameworkTransport(t, left, &frameworkTransportAuth{scopes: []string{"fw-gamma"}}, lawAdapter)
		webHandler := frameworkWebTransport(left, &frameworkTransportAuth{scopes: []string{"fw-gamma"}}, lawAdapter)

		lawBefore, lawBeforeRaw, failed := frameworkWireCall(t, mcpSession, "read", map[string]any{
			"country": "vn",
			"release": "20990101",
			"items":   []any{map[string]any{"handle": "vn:invented:1#dieu-1"}},
		})
		require.False(t, failed)
		require.Equal(t, "20990101", lawBefore["release"])
		require.Empty(t, lawBefore["items"].([]any)[0].(map[string]any)["error"])
		require.Contains(t, string(lawBeforeRaw), oldLawText)

		webLawBefore, webLawBeforeVal := lawWebCall(t, webHandler, map[string]any{
			"country": "vn",
			"release": "20990101",
			"items":   []any{map[string]any{"handle": "vn:invented:1#dieu-1"}},
		})
		require.Equal(t, http.StatusOK, webLawBefore.Code)
		coverage.Check(t, "POST", "/api/v1/read", webLawBefore)
		require.Equal(t, "20990101", webLawBeforeVal["release"])
		require.Contains(t, webLawBefore.Body.String(), oldLawText)

		beforeMCPMap := collectMCPMappingsPages(t, mcpSession, map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A-1", "limit": 150})
		beforeMCPRead := collectMCPReadPages(t, mcpSession, "fw:fw-alpha:1#A-1")
		beforeWebMap := collectWebMappingsPages(t, coverage, webHandler, url.Values{"handle": {"fw:fw-alpha:1#A-1"}, "limit": {"150"}})
		beforeWebRead := collectWebReadPages(t, coverage, webHandler, "fw:fw-alpha:1#A-1")

		assertLawTargetReleaseInEdges(t, beforeMCPMap.edges, "20990101")
		assertLawTargetReleaseInUnits(t, beforeMCPRead.units, "20990101")
		assertLawTargetReleaseInEdges(t, beforeWebMap.edges, "20990101")
		assertLawTargetReleaseInUnits(t, beforeWebRead.units, "20990101")

		_, execErr = authPool.Exec(ctx, `UPDATE corpus_release SET active_db='corpus_vn_20990102', activated_at=now() WHERE country='vn'`)
		require.NoError(t, execErr)

		afterMCPMap := collectMCPMappingsPages(t, mcpSession, map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A-1", "limit": 150})
		afterMCPRead := collectMCPReadPages(t, mcpSession, "fw:fw-alpha:1#A-1")
		afterWebMap := collectWebMappingsPages(t, coverage, webHandler, url.Values{"handle": {"fw:fw-alpha:1#A-1"}, "limit": {"150"}})
		afterWebRead := collectWebReadPages(t, coverage, webHandler, "fw:fw-alpha:1#A-1")

		require.Equal(t, beforeMCPMap.rawPages, afterMCPMap.rawPages)
		require.Equal(t, beforeMCPRead.rawPages, afterMCPRead.rawPages)
		require.Equal(t, beforeWebMap.rawPages, afterWebMap.rawPages)
		require.Equal(t, beforeWebRead.rawPages, afterWebRead.rawPages)
		assertLawTargetReleaseInEdges(t, afterMCPMap.edges, "20990101")
		assertLawTargetReleaseInUnits(t, afterMCPRead.units, "20990101")
		assertLawTargetReleaseInEdges(t, afterWebMap.edges, "20990101")
		assertLawTargetReleaseInUnits(t, afterWebRead.units, "20990101")

		lawExpired, _, expiredFailed := frameworkWireCall(t, mcpSession, "read", map[string]any{
			"country": "vn",
			"release": "20990101",
			"items":   []any{map[string]any{"handle": "vn:invented:1#dieu-1"}},
		})
		require.True(t, expiredFailed)
		require.Equal(t, "release_expired", lawExpired["error"].(map[string]any)["code"])

		webLawExpired, webLawExpiredVal := lawWebCall(t, webHandler, map[string]any{
			"country": "vn",
			"release": "20990101",
			"items":   []any{map[string]any{"handle": "vn:invented:1#dieu-1"}},
		})
		require.Equal(t, http.StatusConflict, webLawExpired.Code)
		coverage.Check(t, "POST", "/api/v1/read", webLawExpired)
		require.Equal(t, "release_expired", webLawExpiredVal["error"].(map[string]any)["code"])

		lawAfter, lawAfterRaw, newFailed := frameworkWireCall(t, mcpSession, "read", map[string]any{
			"country": "vn",
			"release": "20990102",
			"items":   []any{map[string]any{"handle": "vn:invented:1#dieu-1"}},
		})
		require.False(t, newFailed)
		require.Equal(t, "20990102", lawAfter["release"])
		require.Empty(t, lawAfter["items"].([]any)[0].(map[string]any)["error"])
		require.Contains(t, string(lawAfterRaw), newLawText)
		require.NotContains(t, string(lawAfterRaw), oldLawText)

		webLawAfter, webLawAfterVal := lawWebCall(t, webHandler, map[string]any{
			"country": "vn",
			"release": "20990102",
			"items":   []any{map[string]any{"handle": "vn:invented:1#dieu-1"}},
		})
		require.Equal(t, http.StatusOK, webLawAfter.Code)
		coverage.Check(t, "POST", "/api/v1/read", webLawAfter)
		require.Equal(t, "20990102", webLawAfterVal["release"])
		require.Contains(t, webLawAfter.Body.String(), newLawText)
		require.NotContains(t, webLawAfter.Body.String(), oldLawText)
	})
}

type collectedMappings struct {
	rawPages []string
	edges    []map[string]any
}

type collectedRead struct {
	rawPages []string
	units    []map[string]any
}

func edgeEvidenceBySource(edges []map[string]any) map[string]string {
	out := make(map[string]string, len(edges))
	for _, edge := range edges {
		source, _ := edge["source"].(string)
		ev, _ := edge["evidence"].(string)
		out[source] += ev
	}
	return out
}

func assertEntitledEvidenceDiff(t *testing.T, leftEdges, rightEdges []map[string]any, label string) {
	t.Helper()
	leftEv := edgeEvidenceBySource(leftEdges)
	rightEv := edgeEvidenceBySource(rightEdges)
	crossSrc := "001" + strings.Repeat("invented-source", 10)
	require.Equal(t, "Invented quartz private evidence.", leftEv[crossSrc], label)
	require.Equal(t, "Invented nebula private evidence.", rightEv[crossSrc], label)
	require.Empty(t, leftEv["invented-within-moved"], label)
	require.Equal(t, "Invented concealed within evidence.", rightEv["invented-within-moved"], label)
	require.Equal(t, "Invented quartz shared alpha-gamma evidence.", leftEv["invented-cross-alpha-gamma"], label)
	require.Equal(t, "Invented nebula shared alpha-gamma evidence.", rightEv["invented-cross-alpha-gamma"], label)
}

func collectMCPMappingsPages(t *testing.T, session *mcp.ClientSession, base map[string]any) collectedMappings {
	t.Helper()
	args := make(map[string]any, len(base))
	for k, v := range base {
		args[k] = v
	}
	var out collectedMappings
	for page := 0; ; page++ {
		require.Less(t, page, 20)
		val, raw, failed := frameworkWireCall(t, session, "mappings", args)
		require.False(t, failed)
		out.rawPages = append(out.rawPages, string(raw))
		if edges, ok := val["edges"].([]any); ok {
			for _, edge := range edges {
				out.edges = append(out.edges, edge.(map[string]any))
			}
		}
		next, _ := val["next_cursor"].(string)
		if next == "" {
			return out
		}
		args["cursor"] = next
	}
}

func collectMCPReadPages(t *testing.T, session *mcp.ClientSession, handle string) collectedRead {
	t.Helper()
	args := map[string]any{"corpus": "frameworks", "items": []any{map[string]any{"handle": handle}}}
	var out collectedRead
	for page := 0; ; page++ {
		require.Less(t, page, 30)
		val, raw, failed := frameworkWireCall(t, session, "read", args)
		require.False(t, failed)
		out.rawPages = append(out.rawPages, string(raw))
		item := val["items"].([]any)[0].(map[string]any)
		require.Empty(t, item["error"])
		if units, ok := item["units"].([]any); ok {
			for _, unit := range units {
				out.units = append(out.units, unit.(map[string]any))
			}
		}
		next, _ := item["next"].(string)
		if next == "" {
			require.Equal(t, true, item["complete"])
			return out
		}
		require.Equal(t, false, item["complete"])
		args["items"] = []any{map[string]any{"next": next}}
	}
}

func collectWebMappingsPages(t *testing.T, coverage *contracttest.Coverage, handler http.Handler, base url.Values) collectedMappings {
	t.Helper()
	query := url.Values{}
	for k, v := range base {
		query[k] = append([]string(nil), v...)
	}
	var out collectedMappings
	for page := 0; ; page++ {
		require.Less(t, page, 20)
		w, val := frameworkWebCall(t, handler, "GET", "/api/v1/frameworks/mappings", query, nil)
		require.Equal(t, http.StatusOK, w.Code)
		coverage.Check(t, "GET", "/api/v1/frameworks/mappings", w)
		out.rawPages = append(out.rawPages, w.Body.String())
		if edges, ok := val["edges"].([]any); ok {
			for _, edge := range edges {
				out.edges = append(out.edges, edge.(map[string]any))
			}
		}
		next, _ := val["next_cursor"].(string)
		if next == "" {
			return out
		}
		query.Set("cursor", next)
	}
}

func collectWebReadPages(t *testing.T, coverage *contracttest.Coverage, handler http.Handler, handle string) collectedRead {
	t.Helper()
	path := "/api/v1/frameworks/controls/" + url.PathEscape(handle)
	query := url.Values{}
	var out collectedRead
	for page := 0; ; page++ {
		require.Less(t, page, 30)
		w, val := frameworkWebCall(t, handler, "GET", path, query, nil)
		require.Equal(t, http.StatusOK, w.Code)
		coverage.Check(t, "GET", "/api/v1/frameworks/controls/{handle}", w)
		out.rawPages = append(out.rawPages, w.Body.String())
		item := val["items"].([]any)[0].(map[string]any)
		require.Empty(t, item["error"])
		if units, ok := item["units"].([]any); ok {
			for _, unit := range units {
				out.units = append(out.units, unit.(map[string]any))
			}
		}
		next, _ := item["next"].(string)
		if next == "" {
			require.Equal(t, true, item["complete"])
			return out
		}
		require.Equal(t, false, item["complete"])
		query.Set("next", next)
	}
}

func assertMCPTypedMappingsTwin(t *testing.T, left, right *mcp.ClientSession, seesGamma bool) {
	t.Helper()
	cases := []struct {
		name       string
		args       map[string]any
		wantCount  int
		wantPages  int
		wantKinds  []string
		checkGamma bool
		checkAlpha bool
	}{
		{
			name:       "mcp handle fw-alpha outgoing and incoming",
			args:       map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A-1", "limit": 150},
			wantCount:  211,
			wantPages:  2,
			wantKinds:  []string{"within_version", "cross_version", "control_law"},
			checkAlpha: true,
		},
		{
			name:       "mcp handle fw-beta reverse incidence",
			args:       map[string]any{"corpus": "frameworks", "handle": "fw:fw-beta:1#A-1", "limit": 150},
			wantCount:  208,
			wantPages:  2,
			wantKinds:  []string{"cross_version", "control_law"},
			checkGamma: true,
		},
		{
			name:      "mcp handle fw-gamma shared and owned",
			args:      map[string]any{"corpus": "frameworks", "handle": "fw:fw-gamma:1#A-1", "limit": 50},
			wantCount: 2,
			wantPages: 1,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "mcp unequal pair alpha to beta",
			args:      map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-beta:1", "limit": 150},
			wantCount: 205,
			wantPages: 2,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "mcp unequal pair alpha to gamma shared",
			args:      map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-gamma:1", "limit": 50},
			wantCount: 1,
			wantPages: 1,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "mcp equal pair",
			args:      map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-alpha:1", "limit": 2},
			wantCount: 3,
			wantPages: 2,
			wantKinds: []string{"within_version"},
		},
	}
	for _, tc := range cases {
		a := collectMCPMappingsPages(t, left, tc.args)
		b := collectMCPMappingsPages(t, right, tc.args)
		require.Equal(t, a.rawPages, b.rawPages, tc.name)
		require.Len(t, a.rawPages, tc.wantPages, tc.name)
		require.Len(t, a.edges, tc.wantCount, tc.name)
		assertTypedEdgesContract(t, a.edges, tc.wantKinds, tc.checkAlpha, tc.checkGamma, seesGamma, tc.name)
	}
}

func assertWebTypedMappingsTwin(t *testing.T, coverage *contracttest.Coverage, left, right http.Handler, seesGamma bool) {
	t.Helper()
	cases := []struct {
		name       string
		query      url.Values
		wantCount  int
		wantPages  int
		wantKinds  []string
		checkGamma bool
		checkAlpha bool
	}{
		{
			name:       "web handle fw-alpha outgoing and incoming",
			query:      url.Values{"handle": {"fw:fw-alpha:1#A-1"}, "limit": {"150"}},
			wantCount:  211,
			wantPages:  2,
			wantKinds:  []string{"within_version", "cross_version", "control_law"},
			checkAlpha: true,
		},
		{
			name:       "web handle fw-beta reverse incidence",
			query:      url.Values{"handle": {"fw:fw-beta:1#A-1"}, "limit": {"150"}},
			wantCount:  208,
			wantPages:  2,
			wantKinds:  []string{"cross_version", "control_law"},
			checkGamma: true,
		},
		{
			name:      "web handle fw-gamma shared and owned",
			query:     url.Values{"handle": {"fw:fw-gamma:1#A-1"}, "limit": {"50"}},
			wantCount: 2,
			wantPages: 1,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "web unequal pair alpha to beta",
			query:     url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-beta:1"}, "limit": {"150"}},
			wantCount: 205,
			wantPages: 2,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "web unequal pair alpha to gamma shared",
			query:     url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-gamma:1"}, "limit": {"50"}},
			wantCount: 1,
			wantPages: 1,
			wantKinds: []string{"cross_version"},
		},
		{
			name:      "web equal pair",
			query:     url.Values{"from": {"fw:fw-alpha:1"}, "to": {"fw:fw-alpha:1"}, "limit": {"2"}},
			wantCount: 3,
			wantPages: 2,
			wantKinds: []string{"within_version"},
		},
	}
	for _, tc := range cases {
		a := collectWebMappingsPages(t, coverage, left, tc.query)
		b := collectWebMappingsPages(t, coverage, right, tc.query)
		require.Equal(t, a.rawPages, b.rawPages, tc.name)
		require.Len(t, a.rawPages, tc.wantPages, tc.name)
		require.Len(t, a.edges, tc.wantCount, tc.name)
		assertTypedEdgesContract(t, a.edges, tc.wantKinds, tc.checkAlpha, tc.checkGamma, seesGamma, tc.name)
	}
}

func assertMCPTypedReadTwin(t *testing.T, left, right *mcp.ClientSession, seesGamma bool) {
	t.Helper()
	for _, tc := range []struct {
		handle     string
		wantCount  int
		wantPaged  bool
		wantKinds  []string
		checkAlpha bool
		checkGamma bool
		checkHead  bool
	}{
		{"fw:fw-alpha:1#A-1", 211, true, []string{"within_version", "cross_version", "control_law"}, true, false, false},
		{"fw:fw-beta:1#A-1", 208, true, []string{"cross_version", "control_law"}, false, true, false},
		{"fw:fw-gamma:1#A-1", 2, false, []string{"cross_version"}, false, false, true},
	} {
		a := collectMCPReadPages(t, left, tc.handle)
		b := collectMCPReadPages(t, right, tc.handle)
		require.Equal(t, a.rawPages, b.rawPages, tc.handle)
		if tc.wantPaged {
			require.Greater(t, len(a.rawPages), 1, tc.handle)
		}
		if tc.checkHead {
			head := a.units[0]["head"].(map[string]any)
			withheld, _ := head["text_withheld"].(bool)
			require.Equal(t, !seesGamma, withheld, tc.handle)
		}
		edges := extractMappingEdgesFromUnits(a.units)
		require.Len(t, edges, tc.wantCount, tc.handle)
		assertTypedEdgesContract(t, edges, tc.wantKinds, tc.checkAlpha, tc.checkGamma, seesGamma, tc.handle)
	}
}

func assertWebTypedReadTwin(t *testing.T, coverage *contracttest.Coverage, left, right http.Handler, seesGamma bool) {
	t.Helper()
	for _, tc := range []struct {
		handle     string
		wantCount  int
		wantPaged  bool
		wantKinds  []string
		checkAlpha bool
		checkGamma bool
		checkHead  bool
	}{
		{"fw:fw-alpha:1#A-1", 211, true, []string{"within_version", "cross_version", "control_law"}, true, false, false},
		{"fw:fw-beta:1#A-1", 208, true, []string{"cross_version", "control_law"}, false, true, false},
		{"fw:fw-gamma:1#A-1", 2, false, []string{"cross_version"}, false, false, true},
	} {
		a := collectWebReadPages(t, coverage, left, tc.handle)
		b := collectWebReadPages(t, coverage, right, tc.handle)
		require.Equal(t, a.rawPages, b.rawPages, tc.handle)
		if tc.wantPaged {
			require.Greater(t, len(a.rawPages), 1, tc.handle)
		}
		if tc.checkHead {
			head := a.units[0]["head"].(map[string]any)
			withheld, _ := head["text_withheld"].(bool)
			require.Equal(t, !seesGamma, withheld, tc.handle)
		}
		edges := extractMappingEdgesFromUnits(a.units)
		require.Len(t, edges, tc.wantCount, tc.handle)
		assertTypedEdgesContract(t, edges, tc.wantKinds, tc.checkAlpha, tc.checkGamma, seesGamma, tc.handle)
	}
}

func extractMappingEdgesFromUnits(units []map[string]any) []map[string]any {
	var edges []map[string]any
	for _, unit := range units {
		if unit["kind"] == "mapping" {
			edges = append(edges, unit["edge"].(map[string]any))
		}
	}
	return edges
}

func assertTypedEdgesContract(t *testing.T, edges []map[string]any, wantKinds []string, checkAlpha, checkGamma, seesGamma bool, label string) {
	t.Helper()
	seenKinds := map[string]bool{}
	seenRelations := map[string]bool{}
	sawUnresolved := false
	sawReverseToAlpha := false
	sawReverseToBetaFromAlpha := false
	sawGammaEdge := false
	sawSharedEdge := false
	sawLaw := false
	for _, edge := range edges {
		kind := edge["kind"].(string)
		source := edge["source"].(string)
		relation := edge["relation"].(string)
		seenKinds[kind] = true
		seenRelations[relation] = true
		evidence, _ := edge["evidence"].(string)
		switch source {
		case "invented-cross-unresolved":
			sawUnresolved = true
			require.Equal(t, false, edge["resolved"], label)
			to := edge["to"].(map[string]any)
			require.Equal(t, "fw-delta", to["code"], label)
			require.Equal(t, "X-1", to["citation"], label)
		case "invented-cross-reverse-to-alpha":
			sawReverseToAlpha = true
		case "invented-cross-gamma-to-beta":
			sawGammaEdge = true
			if seesGamma {
				require.Equal(t, "Invented gamma private evidence.", evidence, label)
			} else {
				require.Empty(t, evidence, label)
			}
		case "invented-cross-alpha-gamma":
			sawSharedEdge = true
			require.Empty(t, evidence, label)
		case "reviewed-knowledge":
			sawLaw = true
			to := edge["to"].(map[string]any)
			require.Equal(t, "vn", to["country"], label)
			require.Equal(t, "vn:invented:1", to["key"], label)
			require.Equal(t, "dieu-1", to["anchor"], label)
			require.Equal(t, "20990101", to["release"], label)
			require.Equal(t, "Văn bản ngân hàng giả lập.", evidence, label)
		default:
			if strings.HasPrefix(source, "001invented-source") {
				sawReverseToBetaFromAlpha = true
			}
			require.Empty(t, evidence, "%s source=%s", label, source)
		}
	}
	for _, wantKind := range wantKinds {
		require.True(t, seenKinds[wantKind], "%s missing kind %s", label, wantKind)
	}
	require.Len(t, seenKinds, len(wantKinds), label)
	if checkAlpha {
		require.True(t, sawUnresolved, label)
		require.True(t, sawReverseToAlpha, label)
		require.True(t, sawSharedEdge, label)
		require.True(t, sawLaw, label)
		require.True(t, seenRelations["moved-to"], label)
	}
	if checkGamma {
		require.True(t, sawReverseToBetaFromAlpha, label)
		require.True(t, sawGammaEdge, label)
		require.True(t, sawLaw, label)
	}
	if len(wantKinds) == 1 && wantKinds[0] == "within_version" {
		require.True(t, seenRelations["moved-to"], label)
		require.True(t, seenRelations["incorporated-into"], label)
		require.True(t, seenRelations["related"], label)
	}
}

func assertLawTargetReleaseInEdges(t *testing.T, edges []map[string]any, wantRel string) {
	t.Helper()
	found := false
	for _, edge := range edges {
		if edge["kind"] == "control_law" {
			found = true
			to := edge["to"].(map[string]any)
			require.Equal(t, wantRel, to["release"])
		}
	}
	require.True(t, found)
}

func assertLawTargetReleaseInUnits(t *testing.T, units []map[string]any, wantRel string) {
	t.Helper()
	assertLawTargetReleaseInEdges(t, extractMappingEdgesFromUnits(units), wantRel)
}

func lawWebCall(t *testing.T, handler http.Handler, body map[string]any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	r := httptest.NewRequest("POST", "/api/v1/read", strings.NewReader(string(raw)))
	r.AddCookie(&http.Cookie{Name: "__Host-session", Value: strings.Repeat("A", 43)})
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("X-CSRF-Token", strings.Repeat("A", 43))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	var value map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &value))
	return w, value
}
