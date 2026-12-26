//go:build integration

package app

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func advertisedOutputs(t *testing.T, session *mcp.ClientSession) map[string]*jsonschema.Resolved {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	outputs := map[string]*jsonschema.Resolved{}
	for _, tool := range listed.Tools {
		raw, marshalErr := json.Marshal(tool.OutputSchema)
		require.NoError(t, marshalErr)
		var schema jsonschema.Schema
		require.NoError(t, json.Unmarshal(raw, &schema))
		outputs[tool.Name], err = schema.Resolve(nil)
		require.NoError(t, err)
	}
	return outputs
}

func TestFrameworkNavigation_SameForEveryCallerAndSurface(t *testing.T) {
	engine, _, _ := frameworkFixture(t, true, "20990101")
	outline := "/api/v1/frameworks/versions/" + url.PathEscape("fw:fw-alpha:1") + "/outline"
	control := "/api/v1/frameworks/controls/" + url.PathEscape("fw:fw-alpha:1#A-2")
	entry := func(citation, kind string) map[string]any {
		return map[string]any{"citation": citation, "kind": kind, "title": "Invented quartz safeguard"}
	}
	for _, scopes := range [][]string{nil, {"fw-gamma"}, {"*"}} {
		auth := &frameworkTransportAuth{scopes: scopes}
		session, _ := frameworkTransport(t, engine, auth)
		web := frameworkWebTransport(engine, auth)
		outputs := advertisedOutputs(t, session)
		for name, args := range map[string]map[string]any{
			"corpus_status": {}, "quality_gaps": {}, "search": {"query": "quartz"},
			"read":     {"items": []any{map[string]any{"handle": "fw:fw-alpha:1#A-2"}, map[string]any{"handle": "fw:fw-alpha:1"}}},
			"mappings": {"handle": "fw:fw-alpha:1#A-1"},
		} {
			args["corpus"] = "frameworks"
			value, _, failed := frameworkWireCall(t, session, name, args)
			require.False(t, failed, name)
			require.NoError(t, outputs[name].Validate(value), name)
			switch name {
			case "corpus_status":
				version := value["versions"].(map[string]any)["fw:fw-alpha:1"].(map[string]any)
				require.Equal(t, "Invented fw-alpha", version["name"])
				require.Equal(t, "Invented", version["publisher"])
				require.Equal(t, "2099-01-01", version["released"])
				require.Equal(t, float64(1), version["position"])
				_, served := frameworkWebCall(t, web, "GET", "/api/v1/frameworks", nil, nil)
				require.Equal(t, value, served)
			case "read":
				head := value["items"].([]any)[0].(map[string]any)["units"].([]any)[0].(map[string]any)["head"].(map[string]any)
				require.Equal(t, "Invented fw-alpha", head["framework_name"])
				require.Equal(t, entry("A-1", "control"), head["previous"])
				require.Equal(t, entry("A-3", "control"), head["following"])
				_, served := frameworkWebCall(t, web, "GET", control, nil, nil)
				require.Equal(t, value["items"].([]any)[0], served["items"].([]any)[0])
			}
		}
		response, value := frameworkWebCall(t, web, "GET", outline, nil, nil)
		require.Equal(t, 200, response.Code)
		want := []any{}
		for _, citation := range []string{"A", "A-1", "A-2", "A-3"} {
			item := entry(citation, "control")
			item["depth"] = float64(1)
			if citation == "A" {
				item["kind"], item["depth"] = "family", float64(0)
			}
			want = append(want, item)
		}
		require.Equal(t, want, value["entries"])
		require.NotContains(t, response.Body.String(), "nebula")
		require.NotContains(t, response.Body.String(), "publisher title")
		missing, body := frameworkWebCall(t, web, "GET", "/api/v1/frameworks/versions/"+url.PathEscape("fw:fw-alpha:99")+"/outline", nil, nil)
		require.Equal(t, 404, missing.Code)
		require.Equal(t, "not_found", body["error"].(map[string]any)["code"])
		expired, _ := frameworkWebCall(t, web, "GET", outline, url.Values{"release": {"20990102"}}, nil)
		require.Equal(t, 409, expired.Code)
	}
}
