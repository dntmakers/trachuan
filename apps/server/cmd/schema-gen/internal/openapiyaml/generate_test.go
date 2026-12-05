package openapiyaml

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/server/internal/mcpapi"
	"danny.vn/trachuan/apps/server/internal/schemagen"
	"github.com/google/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"
)

func TestRender_ReplacesOnlyOwnedComponents(t *testing.T) {
	out, err := render([]byte(fixture), mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	assertPreserved(t, []byte(fixture), out)
	want, err := schemagen.Components(mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	schemas := child(child(parseTree(t, out), "components"), "schemas")
	for i := 0; i < len(schemas.Content); i += 2 {
		key, value := schemas.Content[i], schemas.Content[i+1]
		if !ownedNames[key.Value] {
			continue
		}
		if key.HeadComment != marker || !strings.Contains(marker, "ChangesOutputSchema") {
			t.Errorf("%s marker: %q", key.Value, key.HeadComment)
		}
		var got, expected any
		err = value.Decode(&got)
		if err != nil {
			t.Fatal(err)
		}
		err = want[key.Value].Decode(&expected)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, expected) {
			t.Errorf("%s differs from ChangesOutputSchema", key.Value)
		}
		err = walk(value, func(n *yaml.Node) error {
			if n.Anchor != "" || n.Kind == yaml.AliasNode {
				t.Errorf("%s holds anchor or alias at line %d", key.Value, n.Line)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if anchor := child(child(child(schemas, "ChangesInput"), "properties"), "document").Anchor; anchor != "changeKey" {
		t.Fatalf("unrelated anchor changed: %q", anchor)
	}
}

func TestRender_EmitsTypedValues(t *testing.T) {
	out, err := render([]byte(fixture), mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	err = yaml.Unmarshal(out, &doc)
	if err != nil {
		t.Fatal(err)
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	date := schemas["ChangeDocumentValidity"].(map[string]any)["properties"].(map[string]any)["eff_from"].(map[string]any)["properties"].(map[string]any)["before"].(map[string]any)
	if !reflect.DeepEqual(date["type"], []any{"string", "null"}) {
		t.Fatalf("nullable date: %#v", date["type"])
	}
	result := schemas["ChangesResult"].(map[string]any)
	closed := map[string]map[string]any{"ChangesResult": result, "counts": result["properties"].(map[string]any)["counts"].(map[string]any)}
	for name := range ownedNames {
		if name != "ChangesResult" {
			closed[name] = schemas[name].(map[string]any)
		}
	}
	for name, schema := range closed {
		if schema["additionalProperties"] != false {
			t.Errorf("%s additionalProperties: %#v", name, schema["additionalProperties"])
		}
	}
	if minimum := closed["counts"]["properties"].(map[string]any)["document_added"].(map[string]any)["minimum"]; minimum != 0 {
		t.Fatalf("count minimum: %#v", minimum)
	}
}

func TestRender_DeterministicBytes(t *testing.T) {
	first, err := render([]byte(fixture), mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	var again []byte
	for i := 0; i < 5; i++ {
		again, err = render([]byte(fixture), mcpapi.ChangesOutputSchema())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(again, first) {
			t.Fatal("render is not deterministic")
		}
	}
	second, err := render(first, mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(second, first) {
		t.Fatal("second run changed bytes")
	}
}

func TestCheck_DetectsDrift(t *testing.T) {
	generated, err := render([]byte(fixture), mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatal(err)
	}
	err = check(generated, mcpapi.ChangesOutputSchema())
	if err != nil {
		t.Fatalf("clean document: %v", err)
	}
	unmarked := bytes.Replace(generated, []byte("    "+marker+"\n"), nil, 1)
	reformatted := bytes.Replace(generated, []byte("  Unrelated:\n"), []byte("  Unrelated:   \n"), 1)
	cases := []struct {
		name   string
		data   []byte
		schema *jsonschema.Schema
		want   string
	}{
		{"envelope condition", generated, envelopeConditionChanged(), errDrift.Error() + ": ChangesResult"},
		{"variant condition", generated, variantConditionChanged(), errDrift.Error() + ": ChangeProvisionText"},
		{"missing marker", unmarked, mcpapi.ChangesOutputSchema(), errDrift.Error() + ": ChangesResult"},
		{"formatting", reformatted, mcpapi.ChangesOutputSchema(), errDrift.Error() + ": document formatting"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := bytes.Clone(tc.data)
			got := check(tc.data, tc.schema)
			if !errors.Is(got, errDrift) || got.Error() != tc.want {
				t.Fatalf("got %v, want %q", got, tc.want)
			}
			if !bytes.Equal(tc.data, before) {
				t.Fatal("check changed its input")
			}
		})
	}
}

func TestCheck_RejectsAliasInOwnedComponent(t *testing.T) {
	err := check([]byte(fixture), mcpapi.ChangesOutputSchema())
	if !errors.Is(err, errAlias) || !strings.Contains(err.Error(), "ChangeDocumentAdded") {
		t.Fatalf("got %v", err)
	}
}
