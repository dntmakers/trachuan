package webapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/server/internal/contracttest"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func TestFrameworks_OpenAPIContract(t *testing.T) {
	c, err := contracttest.Load()
	require.NoError(t, err)
	coverage := contracttest.NewCoverageForTag(c, "frameworks")
	for _, route := range frameworkRoutes() {
		for _, scenario := range []string{"success", "off", "anonymous", "invalid", "expired", "limited", "unavailable", "csrf", "body"} {
			if (scenario == "csrf" || scenario == "body") && route.method != "POST" {
				continue
			}
			t.Run(route.path+"/"+scenario, func(t *testing.T) {
				h, resolver := frameworkHarness(scenario != "off")
				request := webRequest(route.method, route.actual, route.body)
				want := 200
				switch scenario {
				case "off":
					want = 404
				case "anonymous":
					want = 401
					request.Header.Del("Cookie")
				case "invalid":
					want = 400
					if route.method == "POST" {
						request = webRequest(route.method, route.actual, `{"corpus":"frameworks","query":"invented","extra":true}`)
					} else {
						request.URL.RawQuery += "&extra=true"
					}
				case "expired":
					want = 409
					resolver.err = serve.ErrReleaseExpired
				case "unavailable":
					want = 503
					resolver.err = serve.ErrUnavailable
				case "csrf":
					want = 403
					request.Header.Del("X-CSRF-Token")
				case "body":
					want = 413
					request = webRequest(route.method, route.actual, strings.Repeat("x", (64<<10)+1))
				case "limited":
					want = 429
					count := 120
					if route.method == "POST" {
						count = 60
					}
					for range count {
						h.ServeHTTP(httptest.NewRecorder(), webRequest(route.method, route.actual, route.body))
					}
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, request)
				require.Equal(t, want, w.Code)
				require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				coverage.Check(t, route.method, route.path, w)
			})
		}
	}
	require.Empty(t, coverage.Missing())
}

func TestFrameworks_ReadItemErrorsMatchTheContract(t *testing.T) {
	c, err := contracttest.Load()
	require.NoError(t, err)
	coverage := contracttest.NewCoverageForTag(c, "frameworks")
	head := serve.ReadUnit{Kind: "head", Head: &serve.ReadHead{Handle: "fw:fw-alpha:1#A", Citation: "A", Kind: "control", Access: "licensed"}}
	for _, item := range []serve.ReadItemResult{
		{Error: "invalid_item"}, {Error: "invalid_next"}, {Error: "release_expired"}, {Error: "not_found"},
		{Handle: "fw:fw-alpha:1#A", Error: "unit_too_large"},
		{Handle: "fw:fw-alpha:1#A", Units: []serve.ReadUnit{head}, Error: "text_unavailable"},
	} {
		t.Run(item.Error, func(t *testing.T) {
			h, resolver := frameworkHarness(true)
			resolver.engine.items = []serve.ReadItemResult{item}
			var checked []string
			for _, route := range frameworkRoutes() {
				if route.path != "/api/v1/frameworks/controls/{handle}" && route.path != "/api/v1/frameworks/versions/{handle}" {
					continue
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, webRequest(route.method, route.actual, route.body))
				require.Equal(t, 200, w.Code)
				require.Contains(t, w.Body.String(), `"error":"`+item.Error+`"`)
				coverage.Check(t, route.method, route.path, w)
				checked = append(checked, route.path)
			}
			require.Equal(t, []string{"/api/v1/frameworks/versions/{handle}", "/api/v1/frameworks/controls/{handle}"}, checked)
		})
	}
}

func TestFrameworks_SearchRequestContract(t *testing.T) {
	c, err := contracttest.Load()
	require.NoError(t, err)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"corpus":"frameworks","query":"invented","limit":1}`, 200},
		{`{"corpus":"frameworks","query":"invented","limit":50}`, 200},
		{`{"corpus":"frameworks","query":"invented","limit":0}`, 400},
		{`{"corpus":"frameworks","query":"invented","limit":51}`, 400},
		{`{"corpus":"law","query":"invented"}`, 400},
		{`{"corpus":"frameworks","query":"invented","extra":true}`, 400},
		{`{"corpus":"frameworks","query":"invented","versions":null}`, 400},
	} {
		h, resolver := frameworkHarness(true)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, webRequest("POST", "/api/v1/frameworks/search", tc.body))
		require.Equal(t, tc.status, w.Code)
		require.Equal(t, tc.status == 200, c.ValidateRequest("POST", "/api/v1/frameworks/search", []byte(tc.body)) == nil)
		if tc.status != 200 {
			require.Zero(t, resolver.calls)
		}
	}
}

func TestFrameworks_MappingsTypedEdgesContract(t *testing.T) {
	c, err := contracttest.Load()
	require.NoError(t, err)
	coverage := contracttest.NewCoverage(c, []string{"/api/v1/frameworks/mappings"})
	from := serve.MappingEnd{Handle: "fw:fw-alpha:1#A", Citation: "A", Version: "fw:fw-alpha:1", Title: "Invented title"}
	resolvedTo := serve.MappingEnd{Handle: "fw:fw-alpha:1#B", Citation: "B", Version: "fw:fw-alpha:1", Title: "Invented target"}
	unresolvedTo := serve.MappingEnd{Code: "fw-delta", Citation: "X-1", Version: "1"}
	lawTo := serve.MappingEnd{Country: "vn", Key: "vn:vbpl:invented-1", Anchor: "dieu-5", Release: "20990101"}

	for _, tc := range []struct {
		name  string
		query string
		edges []serve.MappingEdge
	}{
		{
			name:  "within_version equal pair moved-to",
			query: "from=fw:fw-alpha:1&to=fw:fw-alpha:1&relation=moved-to",
			edges: []serve.MappingEdge{{Kind: "within_version", From: from, To: resolvedTo, Relation: "moved-to", Source: "invented", Resolved: true}},
		},
		{
			name:  "within_version incorporated-into",
			query: "from=fw:fw-alpha:1&to=fw:fw-alpha:1&relation=incorporated-into",
			edges: []serve.MappingEdge{{Kind: "within_version", From: from, To: resolvedTo, Relation: "incorporated-into", Source: "invented", Resolved: true}},
		},
		{
			name:  "cross_version unresolved",
			query: "handle=fw%3Afw-alpha%3A1%23A&relation=intersects",
			edges: []serve.MappingEdge{{Kind: "cross_version", From: from, To: unresolvedTo, Relation: "intersects", Source: "invented", Resolved: false}},
		},
		{
			name:  "control_law",
			query: "handle=fw%3Afw-alpha%3A1%23A&relation=related",
			edges: []serve.MappingEdge{{Kind: "control_law", From: from, To: lawTo, Relation: "related", Source: "reviewed-knowledge", Resolved: true, Evidence: "Invented law quote."}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, resolver := frameworkHarness(true)
			resolver.engine.edges = tc.edges
			w := httptest.NewRecorder()
			h.ServeHTTP(w, webRequest("GET", "/api/v1/frameworks/mappings?"+tc.query, ""))
			require.Equal(t, 200, w.Code, w.Body.String())
			coverage.Check(t, "GET", "/api/v1/frameworks/mappings", w)
			require.Equal(t, 1, resolver.calls)
		})
	}

	h, resolver := frameworkHarness(true)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, webRequest("GET", "/api/v1/frameworks/mappings?handle=fw%3Afw-alpha%3A1%23A&relation=unknown", ""))
	require.Equal(t, 400, w.Code)
	require.JSONEq(t, `{"error":{"code":"invalid_request","message":"Invalid request."}}`, w.Body.String())
	require.Zero(t, resolver.calls)
	coverage.Check(t, "GET", "/api/v1/frameworks/mappings", w)
}
