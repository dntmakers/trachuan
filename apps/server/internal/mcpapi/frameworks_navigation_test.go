package mcpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/require"
)

var frameworkToolNames = []string{"corpus_status", "mappings", "quality_gaps", "read", "search"}

func optionalAdditions(path string, earlier, current any) error {
	before, isObject := earlier.(map[string]any)
	after, stillObject := current.(map[string]any)
	if !isObject || !stillObject {
		if !reflect.DeepEqual(earlier, current) {
			return fmt.Errorf("%s changed", path)
		}
		return nil
	}
	for key, value := range before {
		next, kept := after[key]
		if !kept {
			return fmt.Errorf("%s.%s removed", path, key)
		}
		if err := optionalAdditions(path+"."+key, value, next); err != nil {
			return err
		}
	}
	for key := range after {
		if _, known := before[key]; !known && !strings.HasSuffix(path, ".properties") {
			return fmt.Errorf("%s.%s added", path, key)
		}
	}
	return nil
}

func schemaValue(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	var decoded any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	return decoded
}

func TestFrameworkSchemas_OnlyOptionalAdditions(t *testing.T) {
	raw, err := os.ReadFile("testdata/framework_output_schemas.json")
	require.NoError(t, err)
	var earlier map[string]any
	require.NoError(t, json.Unmarshal(raw, &earlier))
	require.Len(t, earlier, len(frameworkToolNames))
	for _, name := range frameworkToolNames {
		_, output := frameworkSchemas(name)
		require.NoError(t, optionalAdditions(name, earlier[name], schemaValue(t, output)))
	}
	for _, name := range []string{"search", "mappings", "quality_gaps"} {
		_, output := frameworkSchemas(name)
		require.Equal(t, earlier[name], schemaValue(t, output), name)
	}
}

func TestFrameworkSchemas_ComparisonRefusesOtherChanges(t *testing.T) {
	const earlier = `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"}},"required":["b"],"additionalProperties":false}`
	for body, allowed := range map[string]bool{
		earlier: true,
		`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"},"c":{"type":"string"}},"required":["b"],"additionalProperties":false}`:     true,
		`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"},"c":{"type":"string"}},"required":["b","c"],"additionalProperties":false}`: false,
		`{"type":"object","properties":{"b":{"type":"integer"}},"required":["b"],"additionalProperties":false}`:                                                 false,
		`{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}},"required":["b"],"additionalProperties":false}`:                          false,
		`{"type":"object","properties":{"a":{"type":"string","enum":["x"]},"b":{"type":"integer"}},"required":["b"],"additionalProperties":false}`:              false,
		`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"}},"required":["b"]}`:                                                        false,
	} {
		var before, after any
		require.NoError(t, json.Unmarshal([]byte(earlier), &before))
		require.NoError(t, json.Unmarshal([]byte(body), &after))
		require.Equal(t, allowed, optionalAdditions("invented", before, after) == nil, body)
	}
}

type navigationEngine struct{ *frameworkAdapter }

func (navigationEngine) CorpusStatus(context.Context, serve.StatusRequest, serve.Caller) (serve.StatusResponse, error) {
	return serve.StatusResponse{Metadata: serve.Metadata{Release: "20990101", AccessSetVersion: "invented"}, RetrievalRecipeStatus: "placeholder", Versions: map[string]serve.VersionStatus{
		"fw:fw-alpha:2": {Name: "Invented framework", Publisher: "Invented", Released: "2099-01-02", Position: 1, Access: "licensed", Lineage: serve.Lineage{Supersedes: "fw:fw-alpha:1"}, Sources: []serve.SourceStatus{{Name: "invented.pdf", TextSource: "ocr", TextComplete: true}}},
		"fw:fw-alpha:1": {Name: "Invented framework", Publisher: "Invented", Position: 2, Access: "licensed"},
	}}, nil
}

func (navigationEngine) Read(context.Context, serve.ReadRequest, serve.Caller) (serve.ReadResponse, error) {
	return serve.ReadResponse{Metadata: serve.Metadata{Release: "20990101", AccessSetVersion: "invented"}, Items: []serve.ReadItemResult{{Handle: "fw:fw-alpha:2#A", Complete: true, Units: []serve.ReadUnit{{Kind: "head", Head: &serve.ReadHead{
		Handle: "fw:fw-alpha:2#A", Citation: "A", Kind: "control", Access: "licensed", TextWithheld: true, FrameworkName: "Invented framework",
		Previous: &serve.Outline{Citation: "0", Kind: "section"}, Following: &serve.Outline{Citation: "B", Kind: "control", Title: "Invented next"},
	}}, {Kind: "title_original", Text: "Invented title"},
		{Kind: "body", Text: "Audit:", Format: "label"}, {Kind: "body", Text: "Run it.", Format: "text"},
		{Kind: "body", Text: "$ a \\\n\n  b", Format: "literal", Part: 1, Parts: 2}, {Kind: "body", Text: "A  B", Format: "table", TextSource: "ocr"},
		{Kind: "body", Text: "Invented line"}}}}}, nil
}

func (e navigationEngine) ResolveFrameworks(context.Context, string) (FrameworkLease, error) {
	return FrameworkLease{Engine: e, Done: func() {}}, nil
}

func TestFrameworkSchemas_NavigationResultsMatchAdvertisedSchema(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Frameworks, c.FrameworkResolver = true, navigationEngine{&frameworkAdapter{}}
		c.FrameworkAccess = func(context.Context, int64, []string) (serve.Caller, error) { return serve.Caller{}, nil }
	})
	listed, err := h.session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	seen := 0
	for _, tool := range listed.Tools {
		require.NotContains(t, tool.Name, "outline")
		if !slices.Contains([]string{"corpus_status", "read"}, tool.Name) {
			continue
		}
		seen++
		raw, marshalErr := json.Marshal(tool.OutputSchema)
		require.NoError(t, marshalErr)
		var advertised jsonschema.Schema
		require.NoError(t, json.Unmarshal(raw, &advertised))
		resolved, resolveErr := advertised.Resolve(nil)
		require.NoError(t, resolveErr)
		args := map[string]any{"corpus": "frameworks"}
		if tool.Name == "read" {
			args["items"] = []any{map[string]any{"handle": "fw:fw-alpha:2#A"}}
		}
		value := resultJSON(t, callTool(t, h, tool.Name, args))
		require.NoError(t, resolved.Validate(value))
		if tool.Name == "read" {
			head := value["items"].([]any)[0].(map[string]any)["units"].([]any)[0].(map[string]any)["head"].(map[string]any)
			require.Equal(t, "Invented framework", head["framework_name"])
			require.Equal(t, map[string]any{"citation": "0", "kind": "section"}, head["previous"])
			require.Equal(t, map[string]any{"citation": "B", "kind": "control", "title": "Invented next"}, head["following"])
			var formats []any
			for _, unit := range value["items"].([]any)[0].(map[string]any)["units"].([]any)[1:] {
				formats = append(formats, unit.(map[string]any)["format"])
			}
			require.Equal(t, []any{nil, "label", "text", "literal", "table", nil}, formats)
			label := value["items"].([]any)[0].(map[string]any)["units"].([]any)[2].(map[string]any)
			label["format"] = "invented"
			require.Error(t, resolved.Validate(value))
			label["format"] = "label"
			require.NoError(t, resolved.Validate(value))
			head["unknown"] = "invented"
		} else {
			versions := value["versions"].(map[string]any)
			newest, older := versions["fw:fw-alpha:2"].(map[string]any), versions["fw:fw-alpha:1"].(map[string]any)
			require.Equal(t, "2099-01-02", newest["released"])
			require.Equal(t, float64(1), newest["position"])
			require.Equal(t, "Invented framework", newest["name"])
			require.Equal(t, "Invented", newest["publisher"])
			require.NotContains(t, older, "released")
			newest["unknown"] = "invented"
		}
		require.Error(t, resolved.Validate(value))
	}
	require.Equal(t, 2, seen)
}
