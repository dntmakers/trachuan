package schemagen

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"danny.vn/trachuan/apps/server/internal/mcpapi"
	"github.com/google/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"
)

func TestComponents_ExtractsVariants(t *testing.T) {
	got, err := Components(mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"ChangesResult", "ChangeDocumentAdded", "ChangeDocumentRemoved", "ChangeDocumentValidity", "ChangeProvisionText", "ChangeDocumentKey"}
	if len(got) != len(names) {
		t.Fatalf("got %d components, want %d", len(got), len(names))
	}
	for _, name := range names {
		if got[name] == nil {
			t.Errorf("missing %s", name)
		}
	}
	var root map[string]any
	err = got["ChangesResult"].Decode(&root)
	if err != nil {
		t.Fatal(err)
	}
	items := root["properties"].(map[string]any)["items"].(map[string]any)["items"].(map[string]any)
	mapping := items["discriminator"].(map[string]any)["mapping"].(map[string]any)
	for kind, name := range map[string]string{"document_added": "ChangeDocumentAdded", "document_removed": "ChangeDocumentRemoved", "document_validity": "ChangeDocumentValidity", "provision_text": "ChangeProvisionText", "document_key": "ChangeDocumentKey"} {
		if mapping[kind] != "#/components/schemas/"+name {
			t.Errorf("mapping %s: %v", kind, mapping[kind])
		}
	}
	if root["additionalProperties"] != false {
		t.Error("envelope is not closed")
	}
	counts := root["properties"].(map[string]any)["counts"].(map[string]any)
	minimum := counts["properties"].(map[string]any)["document_added"].(map[string]any)["minimum"]
	if minimum != float64(0) && minimum != 0 {
		t.Fatalf("minimum zero lost: %#v", minimum)
	}
	if counts["additionalProperties"] != false {
		t.Error("counts is not closed")
	}
	all := root["allOf"].([]any)
	if len(all) != 3 || all[0].(map[string]any)["if"] == nil || all[0].(map[string]any)["then"] == nil {
		t.Fatal("conditional boundary lost")
	}
	var provision map[string]any
	err = got["ChangeProvisionText"].Decode(&provision)
	if err != nil {
		t.Fatal(err)
	}
	if provision["if"] == nil || provision["then"] == nil {
		t.Fatal("provision conditional boundary lost")
	}
	var validity map[string]any
	err = got["ChangeDocumentValidity"].Decode(&validity)
	if err != nil {
		t.Fatal(err)
	}
	date := validity["properties"].(map[string]any)["eff_from"].(map[string]any)["properties"].(map[string]any)["before"].(map[string]any)
	if !reflect.DeepEqual(date["type"], []any{"string", "null"}) {
		t.Fatalf("nullable date: %#v", date)
	}
}

func TestComponents_DeterministicAndRejectsKinds(t *testing.T) {
	var first []byte
	for i := 0; i < 10; i++ {
		got, err := Components(mcpapi.ChangesOutputSchema())
		if err != nil {
			t.Fatal(err)
		}
		data, err := yaml.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && !bytes.Equal(data, first) {
			t.Fatal("nondeterministic output")
		}
		first = data
	}
	for _, mode := range []string{"unknown", "duplicate", "missing", "multiple"} {
		t.Run(mode, func(t *testing.T) {
			schema := mcpapi.ChangesOutputSchema()
			items := schema.Properties["items"].Items
			switch mode {
			case "unknown":
				items.OneOf[0].Properties["kind"].Enum = []any{"other"}
			case "duplicate":
				items.OneOf[0].Properties["kind"].Enum = items.OneOf[1].Properties["kind"].Enum
			case "missing":
				items.OneOf = items.OneOf[1:]
			case "multiple":
				items.OneOf[0].Properties["kind"].Enum = []any{"document_added", "document_key"}
			}
			if _, err := Components(schema); err == nil {
				t.Fatal("accepted invalid kinds")
			}
		})
	}
}

func TestCanonicalSchema_PreservesValuesAndBoundaries(t *testing.T) {
	input := map[string]any{"properties": map[string]any{
		"closed": map[string]any{"not": map[string]any{}},
		"other":  map[string]any{"not": map[string]any{}, "description": "kept"},
		"data":   map[string]any{"enum": []any{map[string]any{"not": map[string]any{}}, false, json.Number("0")}},
	}, "required": []any{"z", "a"}, "if": map[string]any{"required": []any{"z"}}, "then": map[string]any{"maxItems": float64(0)}}
	got := canonicalSchema(input).(map[string]any)
	props := got["properties"].(map[string]any)
	if props["closed"] != false {
		t.Fatal("false schema not canonicalized")
	}
	if _, ok := props["other"].(map[string]any); !ok {
		t.Fatal("collapsed schema with other keywords")
	}
	data := props["data"].(map[string]any)["enum"].([]any)
	if _, ok := data[0].(map[string]any); !ok || data[1] != false || data[2] != json.Number("0") {
		t.Fatal("enum data changed")
	}
	if !reflect.DeepEqual(got["required"], []any{"a", "z"}) || got["then"].(map[string]any)["maxItems"] != float64(0) {
		t.Fatal("required or zero changed")
	}
}

func TestComponents_RejectsMalformedSchema(t *testing.T) {
	for _, schema := range []*jsonschema.Schema{nil, {}, {Properties: map[string]*jsonschema.Schema{"items": {}}}} {
		if _, err := Components(schema); err == nil {
			t.Fatal("accepted malformed schema")
		}
	}
}
