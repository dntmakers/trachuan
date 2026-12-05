package schemagen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"
)

func Components(schema *jsonschema.Schema) (map[string]*yaml.Node, error) {
	names := map[string]string{"document_added": "ChangeDocumentAdded", "document_removed": "ChangeDocumentRemoved", "document_validity": "ChangeDocumentValidity", "provision_text": "ChangeProvisionText", "document_key": "ChangeDocumentKey"}
	data, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("serialize changes schema: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var root map[string]any
	err = decoder.Decode(&root)
	if err != nil {
		return nil, fmt.Errorf("decode changes schema: %w", err)
	}
	props, ok := root["properties"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("changes schema missing properties")
	}
	items, ok := props["items"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("changes schema missing items")
	}
	itemSchema, ok := items["items"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("changes schema missing item schema")
	}
	variants, ok := itemSchema["oneOf"].([]any)
	if !ok {
		return nil, fmt.Errorf("changes schema missing variants")
	}
	type variant struct {
		kind, name string
		schema     map[string]any
	}
	extracted := make([]variant, 0, len(variants))
	seen := map[string]bool{}
	for _, value := range variants {
		v, valid := value.(map[string]any)
		if !valid {
			return nil, fmt.Errorf("invalid change variant")
		}
		p, valid := v["properties"].(map[string]any)
		if !valid {
			return nil, fmt.Errorf("variant missing properties")
		}
		k, valid := p["kind"].(map[string]any)
		if !valid {
			return nil, fmt.Errorf("variant missing kind")
		}
		enums, valid := k["enum"].([]any)
		if !valid || len(enums) != 1 {
			return nil, fmt.Errorf("variant kind must have one enum value")
		}
		kind, valid := enums[0].(string)
		name, known := names[kind]
		if !valid || !known || seen[kind] {
			return nil, fmt.Errorf("unknown or duplicate change kind %q", kind)
		}
		seen[kind] = true
		extracted = append(extracted, variant{kind, name, v})
	}
	if len(seen) != len(names) {
		return nil, fmt.Errorf("missing change kinds")
	}
	slices.SortFunc(extracted, func(a, b variant) int {
		if a.kind < b.kind {
			return -1
		}
		if a.kind > b.kind {
			return 1
		}
		return 0
	})
	refs := make([]any, 0, len(extracted))
	mapping := make(map[string]any, len(extracted))
	trees := make(map[string]any, 6)
	for _, v := range extracted {
		ref := "#/components/schemas/" + v.name
		refs = append(refs, map[string]any{"$ref": ref})
		mapping[v.kind] = ref
		trees[v.name] = canonicalSchema(v.schema)
	}
	itemSchema["oneOf"] = refs
	itemSchema["discriminator"] = map[string]any{"propertyName": "kind", "mapping": mapping}
	trees["ChangesResult"] = canonicalSchema(root)
	result := make(map[string]*yaml.Node, len(trees))
	for name, tree := range trees {
		var node yaml.Node
		err = node.Encode(tree)
		if err != nil {
			return nil, fmt.Errorf("encode component %s: %w", name, err)
		}
		result[name] = &node
	}
	return result, nil
}

func canonicalSchema(value any) any {
	schema, ok := value.(map[string]any)
	if !ok {
		return value
	}
	if len(schema) == 1 {
		if not, exists := schema["not"].(map[string]any); exists && len(not) == 0 {
			return false
		}
	}
	for key, child := range schema {
		switch key {
		case "properties", "patternProperties", "$defs", "dependentSchemas":
			if object, valid := child.(map[string]any); valid {
				for k, v := range object {
					object[k] = canonicalSchema(v)
				}
			}
		case "allOf", "anyOf", "oneOf", "prefixItems":
			if list, valid := child.([]any); valid {
				for i, v := range list {
					list[i] = canonicalSchema(v)
				}
			}
		case "not", "if", "then", "else", "items", "additionalProperties", "contains", "propertyNames", "unevaluatedItems", "unevaluatedProperties":
			schema[key] = canonicalSchema(child)
		case "required":
			if list, valid := child.([]any); valid {
				slices.SortFunc(list, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
			}
		}
	}
	return schema
}
