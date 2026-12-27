package mcpapi

import (
	"context"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/require"
)

func TestFrameworkRead_ItemErrorsMatchTheAdvertisedSchema(t *testing.T) {
	head := serve.ReadUnit{Kind: "head", Head: &serve.ReadHead{Handle: "fw:fw-alpha:1#A", Citation: "A", Kind: "control", Access: "licensed"}}
	f := &frameworkAdapter{}
	h := newHarness(t, func(c *Config) {
		c.Frameworks, c.FrameworkResolver = true, f
		c.FrameworkAccess = func(context.Context, int64, []string) (serve.Caller, error) { return serve.Caller{}, nil }
	})
	listed, err := h.session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	var resolved *jsonschema.Resolved
	for _, tool := range listed.Tools {
		if tool.Name != "read" {
			continue
		}
		raw, marshalErr := json.Marshal(tool.OutputSchema)
		require.NoError(t, marshalErr)
		var advertised jsonschema.Schema
		require.NoError(t, json.Unmarshal(raw, &advertised))
		resolved, err = advertised.Resolve(nil)
		require.NoError(t, err)
	}
	require.NotNil(t, resolved)
	for _, item := range []serve.ReadItemResult{
		{Handle: "fw:fw-alpha:1#A", Units: []serve.ReadUnit{head}, Error: "text_unavailable"},
		{Handle: "fw:fw-alpha:1#A", Error: "text_unavailable"},
		{Handle: "fw:fw-alpha:1#A", Error: "unit_too_large"},
		{Error: "invalid_item"},
	} {
		t.Run(item.Error, func(t *testing.T) {
			f.readItems = []serve.ReadItemResult{item}
			result := callTool(t, h, "read", map[string]any{"corpus": "frameworks", "items": []any{map[string]any{"handle": "fw:fw-alpha:1#A"}}})
			require.False(t, result.IsError)
			value := resultJSON(t, result)
			require.NoError(t, resolved.Validate(value))
			got := value["items"].([]any)[0].(map[string]any)
			require.Equal(t, item.Error, got["error"])
			require.Equal(t, false, got["complete"])
			require.NotContains(t, got, "next")
			require.Equal(t, len(item.Units), len(asSlice(got["units"])))
		})
	}
}

func asSlice(value any) []any {
	items, _ := value.([]any)
	return items
}
