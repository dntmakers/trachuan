package retrieval

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func denseLawVectors(t *testing.T) []lawNumberVector {
	t.Helper()
	document, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	recipe := DenseRecipe{Version: 1, Model: document.Model, Dimensions: document.Dimensions, Document: document, DocumentHash: document.Hash(), Query: query, QueryHash: query.Hash()}
	raw, err := json.Marshal(recipe)
	if err != nil {
		t.Fatal(err)
	}
	return lawShapeVectors(t, "dense", raw)
}

func lexicalLawVectors(t *testing.T) []lawNumberVector {
	t.Helper()
	raw, err := lexical.Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	return lawShapeVectors(t, "lexical", raw)
}

func retrievalLawVectors(t *testing.T) []lawNumberVector {
	t.Helper()
	recipe := Recipe3()
	recipe.Abstention.Threshold = new(0.75)
	recipe.Abstention.CalibrationSHA256 = strings.Repeat("a", 64)
	raw, err := recipe.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return lawShapeVectors(t, "retrieval", raw)
}

func lawShapeVectors(t *testing.T, kind string, raw []byte) []lawNumberVector {
	t.Helper()
	var root map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}
	vectors := []lawNumberVector{}
	add := func(name string, root map[string]any) {
		data, marshalErr := json.Marshal(root)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		valid := false
		var shapeValid *bool
		switch kind {
		case "dense":
			recipe, decodeErr := DecodeDenseRecipe(data)
			shapeValid = new(decodeErr == nil)
			running := embedding.QueryRecipe1()
			valid = *shapeValid && ValidateDenseRecipe(recipe, running, running.Dimensions) == nil
		case "lexical":
			recipe, decodeErr := lexical.Decode(data)
			shapeValid = new(decodeErr == nil)
			valid = *shapeValid && recipe.Supported()
		default:
			recipe, decodeErr := DecodeRecipe(data)
			shapeValid = new(decodeErr == nil)
			valid = *shapeValid && recipe.Supported()
		}
		vectors = append(vectors, lawNumberVector{name, kind, string(data), valid, shapeValid})
	}
	add(kind+"-matrix-valid", root)
	var walk func(map[string]any, []string)
	walk = func(object map[string]any, path []string) {
		keys := make([]string, 0, len(object))
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := object[key]
			field := append(append([]string(nil), path...), key)
			name := kind
			for _, part := range field {
				name += "/" + part
			}
			mutate := func(suffix string, replacement any, remove bool) {
				copyData, marshalErr := json.Marshal(root)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				var clone map[string]any
				d := json.NewDecoder(bytes.NewReader(copyData))
				d.UseNumber()
				if decodeErr := d.Decode(&clone); decodeErr != nil {
					t.Fatal(decodeErr)
				}
				parent := clone
				for _, part := range path {
					parent = parent[part].(map[string]any)
				}
				if remove {
					delete(parent, key)
				} else {
					parent[key] = replacement
				}
				add(name+"/"+suffix, clone)
			}
			mutate("missing", nil, true)
			mutate("null", nil, false)
			if _, ok := value.(string); !ok {
				mutate("string", "wrong", false)
			}
			if _, ok := value.(bool); !ok {
				mutate("bool", true, false)
			}
			switch v := value.(type) {
			case string:
				mutate("number", json.Number("123"), false)
				mutate("changed", "unsupported", false)
			case bool:
				mutate("number", json.Number("123"), false)
				mutate("changed", !v, false)
			case json.Number:
				if n, numberErr := strconv.ParseFloat(string(v), 64); numberErr == nil {
					mutate("changed", json.Number(strconv.FormatFloat(n+1, 'f', -1, 64)), false)
				}
				if !strings.ContainsAny(string(v), ".eE") {
					mutate("decimal", json.Number(string(v)+".0"), false)
					mutate("overflow", json.Number(strconv.FormatUint(^uint64(0), 10)), false)
				} else if !strings.ContainsAny(string(v), "eE") {
					mutate("inexact", json.Number(string(v)+"00000000000000001"), false)
				}
			case map[string]any:
				walk(v, field)
			}
		}
		copyData, marshalErr := json.Marshal(root)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		var clone map[string]any
		d := json.NewDecoder(bytes.NewReader(copyData))
		d.UseNumber()
		if decodeErr := d.Decode(&clone); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		parent := clone
		name := kind
		for _, part := range path {
			parent = parent[part].(map[string]any)
			name += "/" + part
		}
		parent["unknown"] = json.Number("1")
		add(name+"/extra", clone)
	}
	walk(root, nil)
	return vectors
}
