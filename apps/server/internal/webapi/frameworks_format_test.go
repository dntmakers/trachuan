package webapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/contracttest"
	"danny.vn/trachuan/apps/server/internal/credential"
	"danny.vn/trachuan/apps/server/internal/limits"
	"danny.vn/trachuan/apps/server/internal/mcpapi"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func TestFrameworks_ReadFormatsEqualMCP(t *testing.T) {
	const route, handle = "/api/v1/frameworks/controls/{handle}", "fw:fw-alpha:1#A"
	c, err := contracttest.Load()
	require.NoError(t, err)
	coverage := contracttest.NewCoverage(c, []string{route})
	web, resolver := frameworkHarness(true)
	resolver.engine.items = []serve.ReadItemResult{{Handle: handle, Next: "invented-next", Units: []serve.ReadUnit{
		{Kind: "head", Head: &serve.ReadHead{Handle: handle, Citation: "A", Kind: "control", Access: "licensed"}},
		{Kind: "title_original", Text: "Invented title"},
		{Kind: "body", Text: "Audit:", Format: "label"},
		{Kind: "body", Text: "Run it.", Format: "text", TextSource: "ocr"},
		{Kind: "body", Text: "A  B\n1  2", Format: "table"},
		{Kind: "body", Text: "Invented line"},
		{Kind: "body", Text: "$ one \\\n\n  <two>", Format: "literal", Part: 1, Parts: 2},
	}}}
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	verifier := &credential.Verifier{Store: bearerStore{now: now}, Clock: clock, Audience: "https://example.test/mcp"}
	tools := &harness{mcp: credential.Middleware(verifier, mcpapi.New(mcpapi.Config{Frameworks: true, FrameworkResolver: resolver, Limiter: limits.New(clock), Clock: clock,
		FrameworkAccess: func(context.Context, int64, []string) (serve.Caller, error) { return serve.Caller{}, nil }}))}

	w := httptest.NewRecorder()
	web.ServeHTTP(w, webRequest("GET", "/api/v1/frameworks/controls/"+url.PathEscape(handle), ""))
	require.Equal(t, 200, w.Code, w.Body.String())
	coverage.Check(t, "GET", route, w)
	want, err := json.Marshal(serve.ReadResponse{Metadata: frameworkMetadata(), Items: resolver.engine.items})
	require.NoError(t, err)
	require.JSONEq(t, string(want), w.Body.String())
	require.Equal(t, w.Body.String(), string(mcpCall(t, tools, "read", `{"corpus":"frameworks","items":[{"handle":"`+handle+`"}]}`)))
}
