package mcpapi

import (
	"context"
	"reflect"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/serve"
)

type frameworkAdapter struct {
	request   any
	release   string
	steps     []string
	edges     []serve.MappingEdge
	readUnits []serve.ReadUnit
	readItems []serve.ReadItemResult
}

func (f *frameworkAdapter) ResolveFrameworks(_ context.Context, rel string) (FrameworkLease, error) {
	f.steps = append(f.steps, "resolve")
	f.release = rel
	return FrameworkLease{Engine: f, Done: func() { f.steps = append(f.steps, "done") }}, nil
}

func (*frameworkAdapter) FrameworkCodes() []string { return []string{"fw-alpha", "fw-beta"} }

func (f *frameworkAdapter) metadata(r any, caller serve.Caller) serve.Metadata {
	f.request = r
	f.steps = append(f.steps, "operation")
	return serve.Metadata{Release: "20990101", AccessSetVersion: "from-engine", AccessUnavailable: caller.AccessUnavailable}
}

func (f *frameworkAdapter) Search(_ context.Context, r serve.Request, c serve.Caller) (serve.Response, error) {
	m := f.metadata(r, c)
	return serve.Response{Release: m.Release, AccessSetVersion: m.AccessSetVersion, AccessUnavailable: m.AccessUnavailable}, nil
}

func (f *frameworkAdapter) Read(_ context.Context, r serve.ReadRequest, c serve.Caller) (serve.ReadResponse, error) {
	if f.readItems != nil {
		return serve.ReadResponse{Metadata: f.metadata(r, c), Items: f.readItems}, nil
	}
	return serve.ReadResponse{Metadata: f.metadata(r, c), Items: []serve.ReadItemResult{{Complete: true, Units: f.readUnits}}}, nil
}

func (f *frameworkAdapter) Outline(r serve.OutlineRequest, c serve.Caller) (serve.OutlineResponse, error) {
	return serve.OutlineResponse{Metadata: f.metadata(r, c)}, nil
}

func (f *frameworkAdapter) CorpusStatus(_ context.Context, r serve.StatusRequest, c serve.Caller) (serve.StatusResponse, error) {
	return serve.StatusResponse{Metadata: f.metadata(r, c), RetrievalRecipeStatus: "placeholder"}, nil
}

func (f *frameworkAdapter) QualityGaps(_ context.Context, r serve.GapsRequest, c serve.Caller) (serve.GapsResponse, error) {
	return serve.GapsResponse{Metadata: f.metadata(r, c), RetrievalRecipeStatus: "placeholder"}, nil
}

func (f *frameworkAdapter) Mappings(_ context.Context, r serve.MappingsRequest, c serve.Caller) (serve.MappingsResponse, error) {
	return serve.MappingsResponse{Metadata: f.metadata(r, c), Edges: f.edges}, nil
}

func TestFrameworkAdapter_ForwardsInputsAndEngineMetadataWithoutCaching(t *testing.T) {
	f := &frameworkAdapter{}
	h := newHarness(t, func(c *Config) {
		c.Frameworks, c.OmitCompactRelated = true, true
		c.FrameworkResolver = f
		c.Caches = NewCaches(time.Now)
		c.FrameworkAccess = func(_ context.Context, id int64, codes []string) (serve.Caller, error) {
			if id != 7 || !reflect.DeepEqual(codes, []string{"fw-alpha", "fw-beta"}) {
				t.Fatal("incorrect access inputs")
			}
			f.steps = append(f.steps, "access")
			return serve.Caller{AccessUnavailable: true}, nil
		}
	})
	for _, tc := range []struct {
		name string
		args map[string]any
		want any
	}{
		{"corpus_status", map[string]any{}, serve.StatusRequest{Release: "20990101"}},
		{"search", map[string]any{"query": "invented", "frameworks": []string{"fw-alpha"}, "versions": []string{"fw:fw-alpha:1"}, "limit": 2, "cursor": "opaque"}, serve.Request{Query: "invented", Release: "20990101", Limit: 2, Cursor: "opaque", Filters: map[string][]string{"frameworks": {"fw-alpha"}, "versions": {"fw:fw-alpha:1"}}}},
		{"read", map[string]any{"items": []any{map[string]any{"handle": "fw:fw-alpha:1#A"}, map[string]any{"next": "opaque"}}}, serve.ReadRequest{Release: "20990101", Items: []serve.ReadItem{{Handle: "fw:fw-alpha:1#A"}, {Next: "opaque"}}}},
		{"quality_gaps", map[string]any{"versions": []string{"fw:fw-alpha:1"}, "kind": "text_incomplete", "cursor": "opaque"}, serve.GapsRequest{Release: "20990101", Versions: []string{"fw:fw-alpha:1"}, Kind: "text_incomplete", Cursor: "opaque"}},
		{"mappings", map[string]any{"from": "fw:fw-alpha:1", "to": "fw:fw-beta:1", "relation": []string{"related"}, "limit": 2, "cursor": "opaque"}, serve.MappingsRequest{Release: "20990101", From: "fw:fw-alpha:1", To: "fw:fw-beta:1", Relations: []string{"related"}, Limit: 2, Cursor: "opaque"}},
	} {
		tc.args["corpus"], tc.args["release"] = "frameworks", "20990101"
		for range 2 {
			f.steps = nil
			result := callTool(t, h, tc.name, tc.args)
			value := resultJSON(t, result)
			if result.IsError || value["release"] != "20990101" || value["access_set_version"] != "from-engine" || value["access_unavailable"] != true {
				t.Fatalf("incorrect engine metadata for %s: %v", tc.name, value)
			}
			if f.release != "20990101" || !reflect.DeepEqual(f.request, tc.want) || !reflect.DeepEqual(f.steps, []string{"resolve", "access", "operation", "done"}) {
				t.Fatalf("incorrect dispatch for %s: request=%+v steps=%v", tc.name, f.request, f.steps)
			}
		}
	}
}

func TestFrameworkMappings_TypedEdgesLawEqualPairAndRelations(t *testing.T) {
	from := serve.MappingEnd{Handle: "fw:fw-alpha:1#A", Citation: "A", Version: "fw:fw-alpha:1", Title: "Invented"}
	resolvedTo := serve.MappingEnd{Handle: "fw:fw-alpha:1#B", Citation: "B", Version: "fw:fw-alpha:1", Title: "Invented B"}
	lawTo := serve.MappingEnd{Country: "vn", Key: "vn:vbpl:invented-1", Anchor: "dieu-5", Release: "20990101"}
	lawEdge := serve.MappingEdge{Kind: "control_law", From: from, To: lawTo, Relation: "related", Source: "reviewed-knowledge", Resolved: true, Evidence: "Invented law quote."}
	withinEdge := serve.MappingEdge{Kind: "within_version", From: from, To: resolvedTo, Relation: "moved-to", Source: "invented", Resolved: true}

	f := &frameworkAdapter{edges: []serve.MappingEdge{lawEdge}, readUnits: []serve.ReadUnit{{Kind: "mapping", Edge: &lawEdge}}}
	h := newHarness(t, func(c *Config) {
		c.Frameworks = true
		c.FrameworkResolver = f
		c.FrameworkAccess = func(context.Context, int64, []string) (serve.Caller, error) { return serve.Caller{}, nil }
	})

	res := callTool(t, h, "mappings", map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A"})
	if res.IsError {
		t.Fatalf("law edge mappings call failed: %+v", res)
	}
	edges := resultJSON(t, res)["edges"].([]any)
	first := edges[0].(map[string]any)
	if first["kind"] != "control_law" || first["to"].(map[string]any)["release"] != "20990101" {
		t.Fatalf("unexpected law edge: %+v", first)
	}

	readRes := callTool(t, h, "read", map[string]any{"corpus": "frameworks", "items": []any{map[string]any{"handle": "fw:fw-alpha:1#A"}}})
	if readRes.IsError {
		t.Fatalf("law edge read call failed: %+v", readRes)
	}

	f.edges = []serve.MappingEdge{withinEdge}
	f.steps = nil
	withinRes := callTool(t, h, "mappings", map[string]any{"corpus": "frameworks", "from": "fw:fw-alpha:1", "to": "fw:fw-alpha:1", "relation": []string{"moved-to"}})
	if withinRes.IsError {
		t.Fatalf("within_version equal pair call failed: %+v", withinRes)
	}
	wantReq := serve.MappingsRequest{From: "fw:fw-alpha:1", To: "fw:fw-alpha:1", Relations: []string{"moved-to"}}
	if !reflect.DeepEqual(f.request, wantReq) {
		t.Fatalf("unexpected forwarded request: %+v", f.request)
	}

	f.steps = nil
	wantError(t, callTool(t, h, "mappings", map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A", "relation": []string{"unknown"}}), "invalid_request")
	if len(f.steps) != 0 {
		t.Fatalf("unknown relation reached engine: %v", f.steps)
	}

	f.edges = []serve.MappingEdge{{Kind: "control_law", From: from, To: serve.MappingEnd{Country: "vn", Key: "vn:vbpl:invented-1", Anchor: "dieu-5", Release: "20990101", Citation: "bad"}, Relation: "related", Source: "reviewed-knowledge", Resolved: true}}
	wantError(t, callTool(t, h, "mappings", map[string]any{"corpus": "frameworks", "handle": "fw:fw-alpha:1#A"}), "unavailable")
}
