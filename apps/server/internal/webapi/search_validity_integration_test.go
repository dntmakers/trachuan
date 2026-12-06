//go:build integration

package webapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchExplicitDateWireIntegration(t *testing.T) {
	engine := taxonomyIntegrationEngine(t)
	h := newHarness(t)
	h.resolver.engine = engine
	for _, detail := range []string{"compact", "full"} {
		args := map[string]any{"country": "vn", "query": "ngân hàng", "as_of": "2099-11-10", "limit": 1, "detail": detail}
		for page := 0; ; page++ {
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			web := webCall(h, "POST", "/api/v1/search", string(raw))
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search","arguments":%s}}`, raw)
			req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer trc_"+strings.Repeat("A", 43))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			response := httptest.NewRecorder()
			h.mcp.ServeHTTP(response, req)
			var envelope struct {
				Result struct {
					Structured json.RawMessage `json:"structuredContent"`
					Content    []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"result"`
			}
			if err = json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if web.Code != 200 || len(envelope.Result.Content) != 1 || !bytes.Equal(web.Body.Bytes(), envelope.Result.Structured) || string(envelope.Result.Structured) != envelope.Result.Content[0].Text {
				t.Fatalf("transport mismatch: web %s MCP %s", web.Body.String(), response.Body.String())
			}
			for _, internal := range []string{`"unresolved"`, `"as_of"`, `"decisions"`} {
				if bytes.Contains(web.Body.Bytes(), []byte(internal)) {
					t.Fatalf("internal field %s in search: %s", internal, web.Body.String())
				}
			}
			var result struct {
				Documents map[string]struct {
					Status map[string]any `json:"status"`
				} `json:"documents"`
				Gaps []struct {
					Kind string `json:"kind"`
				} `json:"gaps"`
				Next string `json:"next_cursor"`
			}
			if err = json.Unmarshal(web.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Documents) != 1 {
				t.Fatalf("documents: %s", web.Body.String())
			}
			for _, doc := range result.Documents {
				if len(doc.Status) != 3 || doc.Status["class"] != "unknown" || doc.Status["current"] != false || doc.Status["basis"] != "document_dates" {
					t.Fatalf("status: %v", doc.Status)
				}
			}
			notices := 0
			for _, gap := range result.Gaps {
				if gap.Kind == "historical_document_dates" {
					notices++
				}
			}
			if notices != 1 {
				t.Fatalf("notices: %s", web.Body.String())
			}
			if result.Next == "" {
				if page < 1 {
					t.Fatal("no later page")
				}
				break
			}
			if page > 3 {
				t.Fatal("pagination did not end")
			}
			args["cursor"] = result.Next
		}
	}
	read := webCall(h, "POST", "/api/v1/read", `{"country":"vn","items":[{"handle":"vn:1"}]}`)
	for _, internal := range []string{`"unresolved"`, `"as_of"`, `"decisions"`} {
		if bytes.Contains(read.Body.Bytes(), []byte(internal)) {
			t.Fatalf("internal field %s in read: %s", internal, read.Body.String())
		}
	}
	var result struct {
		Items []struct {
			Document struct {
				Status map[string]any `json:"status"`
			} `json:"document"`
		} `json:"items"`
	}
	if err := json.Unmarshal(read.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if read.Code != 200 || len(result.Items) != 1 || result.Items[0].Document.Status["class"] != "in_force" || result.Items[0].Document.Status["current"] != true {
		t.Fatalf("read: %s", read.Body.String())
	}
}
