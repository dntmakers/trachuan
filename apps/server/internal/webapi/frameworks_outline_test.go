package webapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"

	"danny.vn/trachuan/apps/server/internal/contracttest"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

const outlineRoute = "/api/v1/frameworks/versions/{handle}/outline"

func outlinePath(handle string) string {
	return "/api/v1/frameworks/versions/" + url.PathEscape(handle) + "/outline"
}

func TestFrameworkOutline_ForwardsReleaseAndHandle(t *testing.T) {
	h, resolver := frameworkHarness(true)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, webRequest("GET", outlinePath("fw:fw-alpha:1")+"?release=20990101", ""))
	require.Equal(t, 200, w.Code)
	require.Equal(t, serve.OutlineRequest{Release: "20990101", Handle: "fw:fw-alpha:1"}, resolver.engine.outline)
	require.JSONEq(t, `{"release":"20990101","access_set_version":"invented-access","entries":[{"citation":"A","kind":"section","depth":0},{"citation":"A.1","kind":"control","title":"Invented title","depth":1}]}`, w.Body.String())
	for _, query := range []string{"next=opaque", "cursor=opaque", "limit=1", "handle=fw:fw-beta:1", "release="} {
		h, resolver = frameworkHarness(true)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, webRequest("GET", outlinePath("fw:fw-alpha:1")+"?"+query, ""))
		require.Equal(t, 400, w.Code, query)
		require.Zero(t, resolver.calls)
	}
}

func TestFrameworkOutline_HandleAndEditionErrors(t *testing.T) {
	c, err := contracttest.Load()
	require.NoError(t, err)
	coverage := contracttest.NewCoverage(c, []string{outlineRoute})
	for _, handle := range []string{"fw:fw-alpha:1#A", "fw:fw-alpha", "vn:vbpl:invented", "fw%3Afw-alpha%3A1"} {
		h, resolver := frameworkHarness(true)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, webRequest("GET", outlinePath(handle), ""))
		require.Equal(t, 400, w.Code, handle)
		require.JSONEq(t, `{"error":{"code":"invalid_handle","message":"Invalid handle."}}`, w.Body.String())
		require.Zero(t, resolver.calls)
		coverage.Check(t, "GET", outlineRoute, w)
	}
	h, resolver := frameworkHarness(true)
	resolver.engine.err = serve.ErrNotFound
	w := httptest.NewRecorder()
	h.ServeHTTP(w, webRequest("GET", outlinePath("fw:fw-alpha:99"), ""))
	require.Equal(t, 404, w.Code)
	require.JSONEq(t, `{"error":{"code":"not_found","message":"Not found."}}`, w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.Equal(t, 1, resolver.done)
	coverage.Check(t, "GET", outlineRoute, w)
}

func largestEditionOutline(title string) []serve.OutlineEntry {
	entries := make([]serve.OutlineEntry, 0, 1216)
	for i := range 1216 {
		entries = append(entries, serve.OutlineEntry{Outline: serve.Outline{Citation: fmt.Sprintf("AA-%d(%d)", i/8+1, i%8), Kind: "enhancement", Title: title}, Depth: min(i%8, 2)})
	}
	return entries
}

func TestFrameworkOutline_LargestEditionFitsOneResponse(t *testing.T) {
	c, err := contracttest.Load()
	require.NoError(t, err)
	coverage := contracttest.NewCoverage(c, []string{outlineRoute})
	for name, title := range map[string]string{
		"usual titles": "Invented safeguard title of a usual length",
		"long titles":  "Tên mục kiểm soát tự đặt rất dài để đo kích thước lớn nhất của mục lục một phiên bản, gồm nhiều từ có dấu và lặp lại nội dung để đủ hai trăm ký tự cho mỗi mục trong danh sách này",
	} {
		h, resolver := frameworkHarness(true)
		resolver.engine.entries = largestEditionOutline(title)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, webRequest("GET", outlinePath("fw:fw-alpha:1"), ""))
		require.Equal(t, 200, w.Code)
		coverage.Check(t, "GET", outlineRoute, w)
		t.Logf("%s: 1216 entries, %d bytes", name, w.Body.Len())
		encoded, marshalErr := json.Marshal(serve.OutlineResponse{Metadata: frameworkMetadata(), Entries: resolver.engine.entries})
		require.NoError(t, marshalErr)
		require.Equal(t, len(encoded), w.Body.Len())
		require.Less(t, w.Body.Len(), serve.OutlineBytesMax)
	}
}

func BenchmarkFrameworkOutline_LargestEdition(b *testing.B) {
	h, resolver := frameworkHarness(true)
	resolver.engine.entries = largestEditionOutline("Invented safeguard title of a usual length")
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i%100 == 99 {
			b.StopTimer()
			h, resolver = frameworkHarness(true)
			resolver.engine.entries = largestEditionOutline("Invented safeguard title of a usual length")
			b.StartTimer()
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, webRequest("GET", outlinePath("fw:fw-alpha:1"), ""))
		if w.Code != 200 {
			b.Fatal(w.Code)
		}
	}
}
