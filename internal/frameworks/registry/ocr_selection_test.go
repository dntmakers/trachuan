package registry

import (
	"strings"
	"testing"
)

func TestParse_OCRPreparation(t *testing.T) {
	base := strings.NewReplacer("alpha.txt", "alpha.pdf", "role: text", "role: guide", "format: txt", "format: pdf").Replace(validRegistry())
	mapping := "    ocr:\n      schema_version: 1\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n"
	for _, tc := range []struct {
		name, input string
		ok          bool
	}{
		{"guide PDF", base + mapping, true},
		{"text PDF", strings.Replace(base, "role: guide", "role: text", 1) + mapping, true},
		{"unknown source", base + strings.Replace(mapping, "alpha.pdf", "other.pdf", 1), false},
		{"wrong role", strings.Replace(base, "role: guide", "role: catalog", 1) + mapping, false},
		{"wrong format", strings.Replace(base, "format: pdf", "format: txt", 1) + mapping, false},
		{"unknown field", base + mapping + "      extra: x\n", false},
		{"missing terms", base + strings.Replace(mapping, "      vision_terms: invented-vision\n", "", 1), false},
		{"wrong recipe", base + strings.Replace(mapping, "framework-ocr-vision-1", "other", 1), false},
		{"wrong version", base + strings.Replace(mapping, "schema_version: 1", "schema_version: 2", 1), false},
		{"null", base + "    ocr: null\n", false},
		{"numeric terms", base + strings.Replace(mapping, "vision_terms: invented-vision", "vision_terms: 123", 1), false},
		{"invalid terms identifier", base + strings.Replace(mapping, "vision_terms: invented-vision", "vision_terms: 'invalid id'", 1), false},
		{"boolean terms", base + strings.Replace(mapping, "checker_terms: invented-checker", "checker_terms: true", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tc.input))
			if (err == nil) != tc.ok {
				t.Fatalf("Parse error = %v, want success %v", err, tc.ok)
			}
		})
	}
}
