package taxonomy

import (
	"encoding/json"
	"strings"
	"testing"
)

func syntheticInheritanceReference() map[string]any {
	return map[string]any{
		"labeler_fragments": 0,
		"country":           "vn",
		"release":           "20990101_1",
		"seed":              7,
		"draw_rule":         AdjudicatedDrawRule,
		"labeler":           "synthetic-labeler",
		"articles": []any{
			map[string]any{"document_key": "vn:vbpl:1", "anchor": "dieu-1", "own_text_sha256": OwnTextSHA256("synthetic one"), "codes": []any{"1.1.c1"}},
			map[string]any{"document_key": "vn:vbpl:1", "anchor": "dieu-2", "own_text_sha256": OwnTextSHA256("synthetic two"), "codes": []any{"1.1"}, "no_node": true},
		},
	}
}

func encodeInheritanceReference(t *testing.T, value map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReadInheritanceReference_AcceptsFrozenSet(t *testing.T) {
	got, err := ReadInheritanceReference(encodeInheritanceReference(t, syntheticInheritanceReference()))
	if err != nil {
		t.Fatal(err)
	}
	if got.DrawRule != AdjudicatedDrawRule || len(got.Articles) != 2 || got.Articles[1].Codes[0] != "1.1" || !got.Articles[1].NoNode {
		t.Fatalf("reference: %+v", got)
	}
}

func TestReadInheritanceReference_RejectsInvalidSets(t *testing.T) {
	article := func(v map[string]any, i int) map[string]any { return v["articles"].([]any)[i].(map[string]any) }
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		raw    string
	}{
		{name: "not json", raw: "{"},
		{name: "trailing data", raw: string(encodeInheritanceReference(t, syntheticInheritanceReference())) + "{}"},
		{name: "unknown field", change: func(v map[string]any) { v["extra"] = true }},
		{name: "draw rule", change: func(v map[string]any) { v["draw_rule"] = DrawRuleVersion }},
		{name: "country", change: func(v map[string]any) { v["country"] = "" }},
		{name: "release", change: func(v map[string]any) { v["release"] = "" }},
		{name: "labeler", change: func(v map[string]any) { v["labeler"] = "" }},
		{name: "no articles", change: func(v map[string]any) { v["articles"] = []any{} }},
		{name: "empty key", change: func(v map[string]any) { article(v, 0)["document_key"] = "" }},
		{name: "empty anchor", change: func(v map[string]any) { article(v, 0)["anchor"] = "" }},
		{name: "short text hash", change: func(v map[string]any) { article(v, 0)["own_text_sha256"] = "abc" }},
		{name: "upper text hash", change: func(v map[string]any) {
			article(v, 0)["own_text_sha256"] = strings.ToUpper(OwnTextSHA256("synthetic one"))
		}},
		{name: "no codes", change: func(v map[string]any) { article(v, 0)["codes"] = []any{} }},
		{name: "empty code", change: func(v map[string]any) { article(v, 0)["codes"] = []any{""} }},
		{name: "duplicate code", change: func(v map[string]any) { article(v, 0)["codes"] = []any{"1.1.c1", "1.1.c1"} }},
		{name: "duplicate article", change: func(v map[string]any) { article(v, 1)["anchor"] = "dieu-1" }},
		{name: "level 2 only marker", change: func(v map[string]any) { article(v, 0)["level_2_only_codes"] = []any{"1.1.c1"} }},
		{name: "confirmed empty marker", change: func(v map[string]any) { article(v, 0)["confirmed_empty"] = true }},
		{name: "no node with two codes", change: func(v map[string]any) { article(v, 1)["codes"] = []any{"1.1", "1.2"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.raw)
			if tc.change != nil {
				value := syntheticInheritanceReference()
				tc.change(value)
				data = encodeInheritanceReference(t, value)
			}
			if _, err := ReadInheritanceReference(data); err == nil {
				t.Fatal("accepted invalid reference")
			}
		})
	}
}
