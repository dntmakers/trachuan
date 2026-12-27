package mcpapi

import (
	"context"
	"encoding/json"

	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type frameworkInput struct {
	Corpus  string `json:"corpus"`
	Release string `json:"release,omitempty"`
}

type frameworkSearchInput struct {
	frameworkInput
	Query      string   `json:"query"`
	Frameworks []string `json:"frameworks,omitempty"`
	Versions   []string `json:"versions,omitempty"`
	Limit      int      `json:"limit,omitempty"`
	Cursor     string   `json:"cursor,omitempty"`
}

type frameworkReadInput struct {
	frameworkInput
	Items []serve.ReadItem `json:"items"`
}

type frameworkOutlineInput struct {
	frameworkInput
	Handle string `json:"handle"`
}

type frameworkGapsInput struct {
	frameworkInput
	Versions []string `json:"versions,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Cursor   string   `json:"cursor,omitempty"`
}

type frameworkMappingsInput struct {
	frameworkInput
	Handle   string   `json:"handle,omitempty"`
	From     string   `json:"from,omitempty"`
	To       string   `json:"to,omitempty"`
	Relation []string `json:"relation,omitempty"`
	Limit    int      `json:"limit,omitempty"`
	Cursor   string   `json:"cursor,omitempty"`
}

func frameworkSchemas(name string) (*jsonschema.Schema, *jsonschema.Schema) {
	var input, output *jsonschema.Schema
	switch name {
	case "corpus_status":
		input, output = schemaFor[frameworkInput](), schemaFor[serve.StatusResponse]()
	case "search":
		input, output = schemaFor[frameworkSearchInput](), schemaFor[serve.Response]()
	case "read":
		input, output = schemaFor[frameworkReadInput](), schemaFor[serve.ReadResponse]()
		input.Properties["items"].MaxItems = ptrInt(retrieval.ReadItemsMax)
		input.Properties["items"].Type = "array"
		input.Properties["items"].Types = nil
	case "outline":
		input, output = schemaFor[frameworkOutlineInput](), schemaFor[serve.OutlineResponse]()
	case "quality_gaps":
		input, output = schemaFor[frameworkGapsInput](), schemaFor[serve.GapsResponse]()
	case "mappings":
		input, output = schemaFor[frameworkMappingsInput](), schemaFor[serve.MappingsResponse]()
	default:
		return nil, nil
	}
	input.Properties["corpus"].Enum = []any{"frameworks"}
	for _, filter := range []string{"frameworks", "versions", "relation"} {
		if p := input.Properties[filter]; p != nil {
			p.Type, p.Types = "array", nil
		}
	}
	if name == "mappings" {
		input.OneOf = []*jsonschema.Schema{
			{Required: []string{"handle"}, Not: &jsonschema.Schema{AnyOf: []*jsonschema.Schema{{Required: []string{"from"}}, {Required: []string{"to"}}}}},
			{Required: []string{"from", "to"}, Not: &jsonschema.Schema{Required: []string{"handle"}}},
		}
		input.Properties["handle"].Description = "Framework control handle; returns incoming, outgoing and reviewed law edges."
		input.Properties["from"].Description = "Source framework version handle; equal from and to select within-version edges."
		input.Properties["to"].Description = "Target framework version handle; equal from and to select within-version edges."
		input.Properties["relation"].Items.Enum = frameworkMappingRelations()
	}
	if p := input.Properties["limit"]; p != nil {
		p.Minimum = ptrFloat(1)
		p.Maximum = ptrFloat(retrieval.MaxLimit)
		if name == "mappings" {
			p.Maximum = ptrFloat(200)
		}
	}
	if p := input.Properties["cursor"]; p != nil {
		p.MaxLength = ptrInt(2048)
	}
	optionalEmptyFields(output)
	switch name {
	case "mappings":
		tightenMappingEdgeSchema(output.Properties["edges"].Items)
	case "read":
		unit := output.Properties["items"].Items.Properties["units"].Items
		unit.Properties["format"].Enum = []any{"text", "label", "literal", "table"}
		tightenMappingEdgeSchema(unit.Properties["edge"])
	}
	return input, output
}

func frameworkMappingRelations() []any {
	return []any{"equivalent", "subset", "superset", "intersects", "related", "moved-to", "incorporated-into"}
}

func closedMappingObject(properties map[string]*jsonschema.Schema, required []string) *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:                 "object",
		Properties:           properties,
		Required:             required,
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
	}
}

func mappingResolvedEndSchema() *jsonschema.Schema {
	return closedMappingObject(map[string]*jsonschema.Schema{
		"handle":   {Type: "string"},
		"citation": {Type: "string"},
		"version":  {Type: "string"},
		"title":    {Type: "string"},
	}, []string{"handle", "citation", "version"})
}

func mappingUnresolvedEndSchema() *jsonschema.Schema {
	return closedMappingObject(map[string]*jsonschema.Schema{
		"code":     {Type: "string"},
		"citation": {Type: "string"},
		"version":  {Type: "string"},
	}, []string{"code", "citation", "version"})
}

func mappingLawEndSchema() *jsonschema.Schema {
	return closedMappingObject(map[string]*jsonschema.Schema{
		"country": {Type: "string"},
		"key":     {Type: "string"},
		"anchor":  {Type: "string"},
		"release": {Type: "string"},
	}, []string{"country", "key", "anchor", "release"})
}

func tightenMappingEdgeSchema(edge *jsonschema.Schema) {
	if edge == nil {
		return
	}
	edge.Type, edge.Types = "object", nil
	edge.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
	edge.Required = []string{"kind", "from", "to", "relation", "source", "resolved"}
	edge.Properties["kind"].Enum = []any{"within_version", "cross_version", "control_law"}
	edge.Properties["relation"].Enum = frameworkMappingRelations()
	edge.Properties["text_source"].Enum = []any{"ocr", "ocr_agent_corrected"}
	edge.Properties["from"] = &jsonschema.Schema{OneOf: []*jsonschema.Schema{mappingResolvedEndSchema(), mappingUnresolvedEndSchema()}}
	edge.Properties["to"] = &jsonschema.Schema{OneOf: []*jsonschema.Schema{mappingResolvedEndSchema(), mappingUnresolvedEndSchema(), mappingLawEndSchema()}}
}

func toolCall[In, Out any](cfg Config, name string, run func(context.Context, In) (Out, error)) (*jsonschema.Schema, *jsonschema.Schema, func(context.Context, json.RawMessage) (*mcp.CallToolResult, error)) {
	input, output, lawCall := lawToolCall(cfg, name, run)
	if !cfg.Frameworks {
		return input, output, lawCall
	}
	return frameworkToolCall(cfg, name, input, output, lawCall)
}

func frameworkToolCall(cfg Config, name string, input, output *jsonschema.Schema, lawCall func(context.Context, json.RawMessage) (*mcp.CallToolResult, error)) (*jsonschema.Schema, *jsonschema.Schema, func(context.Context, json.RawMessage) (*mcp.CallToolResult, error)) {
	frameworkInput, frameworkOutput := frameworkSchemas(name)
	if frameworkInput == nil {
		return input, output, lawCall
	}
	combinedInput := &jsonschema.Schema{Type: "object", AnyOf: []*jsonschema.Schema{input, frameworkInput}}
	combinedOutput := &jsonschema.Schema{Type: "object", AnyOf: []*jsonschema.Schema{output, frameworkOutput}}
	if name == "mappings" {
		combinedInput = frameworkInput
		combinedOutput = &jsonschema.Schema{Type: "object", AnyOf: []*jsonschema.Schema{frameworkOutput, schemaFor[errorResult]()}}
	}
	resolved, err := combinedInput.Resolve(nil)
	if err != nil {
		panic("invalid combined tool input schema")
	}
	validatedOutput, err := combinedOutput.Resolve(nil)
	if err != nil {
		panic("invalid combined tool output schema")
	}
	return combinedInput, combinedOutput, func(ctx context.Context, raw json.RawMessage) (*mcp.CallToolResult, error) {
		if lawCall != nil && !frameworkVisible(ctx) {
			return lawCall(ctx, raw)
		}
		var value map[string]any
		if json.Unmarshal(raw, &value) != nil || resolved.Validate(value) != nil {
			return nil, invalidRequest{}
		}
		if value["corpus"] != "frameworks" {
			return lawCall(ctx, raw)
		}
		out, err := cfg.frameworkCall(ctx, name, raw)
		if err != nil {
			return nil, err
		}
		result, data, err := encodeResult(out, false)
		if err != nil || validatedOutput.Validate(data) != nil {
			return nil, serve.ErrUnavailable
		}
		return result, nil
	}
}
