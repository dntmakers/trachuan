package openapiyaml

import (
	"slices"
	"testing"

	"danny.vn/trachuan/apps/server/internal/mcpapi"
	"github.com/google/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"
)

const fixture = `openapi: 3.1.0
info: {title: fixture, version: '1'}
paths:
  /changes:
    get:
      responses:
        '200':
          content:
            application/json:
              schema: {$ref: '#/components/schemas/ChangesResult'}
components:
  schemas:
    ChangesInput:
      type: object
      properties:
        document: &changeKey {type: string, pattern: '^vn:', minLength: 4}
    ChangesResult: {type: object}
    ChangeDocumentAdded:
      type: object
      properties:
        key: *changeKey
        cause: &changeCause {type: string}
    ChangeDocumentRemoved:
      properties:
        cause: *changeCause
    ChangeDocumentValidity: {}
    ChangeProvisionText: {}
    ChangeDocumentKey: {}
    # Unrelated keeps this comment.
    Unrelated:
      description: "Kept: as written"
      required: [b, a]
      properties:
        key: *changeKey
        flag: {type: boolean, default: false}
        zero: {type: integer, minimum: 0}
`

var ownedNames = map[string]bool{"ChangesResult": true, "ChangeDocumentAdded": true, "ChangeDocumentRemoved": true, "ChangeDocumentValidity": true, "ChangeProvisionText": true, "ChangeDocumentKey": true}

func variant(schema *jsonschema.Schema, kind string) *jsonschema.Schema {
	for _, v := range schema.Properties["items"].Items.OneOf {
		if v.Properties["kind"].Enum[0] == kind {
			return v
		}
	}
	return nil
}

func envelopeConditionChanged() *jsonschema.Schema {
	schema := mcpapi.ChangesOutputSchema()
	schema.AllOf[2].Then.Not.Required = []string{"next_cursor"}
	return schema
}

func variantConditionChanged() *jsonschema.Schema {
	schema := mcpapi.ChangesOutputSchema()
	variant(schema, "provision_text").Then.Not.Required = []string{"anchor"}
	return schema
}

func parseTree(t *testing.T, data []byte) *yaml.Node {
	t.Helper()
	var root yaml.Node
	err := yaml.Unmarshal(data, &root)
	if err != nil {
		t.Fatal(err)
	}
	return root.Content[0]
}

func child(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func keys(node *yaml.Node) []string {
	var out []string
	for i := 0; i < len(node.Content); i += 2 {
		out = append(out, node.Content[i].Value)
	}
	return out
}

func sameTree(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.Style != b.Style || a.Tag != b.Tag || a.Value != b.Value || a.Anchor != b.Anchor || a.HeadComment != b.HeadComment || a.LineComment != b.LineComment || a.FootComment != b.FootComment || len(a.Content) != len(b.Content) {
		return false
	}
	for i := range a.Content {
		if !sameTree(a.Content[i], b.Content[i]) {
			return false
		}
	}
	return true
}

func assertPreserved(t *testing.T, in, out []byte) {
	t.Helper()
	before, after := parseTree(t, in), parseTree(t, out)
	if !slices.Equal(keys(before), keys(after)) {
		t.Fatalf("top-level keys changed: %v -> %v", keys(before), keys(after))
	}
	for _, key := range keys(before) {
		if key != "components" && !sameTree(child(before, key), child(after, key)) {
			t.Errorf("top-level %s changed", key)
		}
	}
	bc, ac := child(before, "components"), child(after, "components")
	for _, key := range keys(bc) {
		if key != "schemas" && !sameTree(child(bc, key), child(ac, key)) {
			t.Errorf("components.%s changed", key)
		}
	}
	bs, as := child(bc, "schemas"), child(ac, "schemas")
	if !slices.Equal(keys(bs), keys(as)) {
		t.Fatalf("schema order changed: %v -> %v", keys(bs), keys(as))
	}
	for i := 0; i < len(bs.Content); i += 2 {
		name := bs.Content[i].Value
		if !ownedNames[name] && (!sameTree(bs.Content[i], as.Content[i]) || !sameTree(bs.Content[i+1], as.Content[i+1])) {
			t.Errorf("unrelated schema %s changed", name)
		}
	}
}
