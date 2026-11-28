package registry

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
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
		{"binary key", base + "    !!binary b2Ny: null\n", false},
		{"tagged field", base + strings.Replace(mapping, "schema_version: 1", "schema_version: !!int 1", 1), false},
		{"non-specific tag", base + strings.Replace(mapping, "schema_version: 1", "schema_version: ! 1", 1), false},
		{"non-specific tag with BOM", string(rune(0xfeff)) + base + strings.Replace(mapping, "schema_version: 1", "schema_version: ! 1", 1), false},
		{"tagged root key with BOM", string(rune(0xfeff)) + "! " + base, false},
		{"non-specific tag with CR lines", strings.ReplaceAll(base+strings.Replace(mapping, "schema_version: 1", "schema_version: ! 1", 1), "\n", "\r"), false},
		{"non-specific tag with NEL lines", strings.ReplaceAll(base+strings.Replace(mapping, "schema_version: 1", "schema_version: ! 1", 1), "\n", string(rune(0x85))), false},
		{"non-specific tag with line separator", strings.ReplaceAll(base+strings.Replace(mapping, "schema_version: 1", "schema_version: ! 1", 1), "\n", string(rune(0x2028))), false},
		{"non-specific tag with paragraph separator", strings.ReplaceAll(base+strings.Replace(mapping, "schema_version: 1", "schema_version: ! 1", 1), "\n", string(rune(0x2029))), false},
		{"NEL lines without tags", strings.ReplaceAll(base+mapping, "\n", string(rune(0x85))), true},
		{"non-specific tag after Unicode", strings.Replace(base, "name: Alpha", "name: 'É'", 1) + strings.Replace(mapping, "schema_version: 1", "schema_version: ! 1", 1), false},
		{"non-specific tag after Unicode on same line", strings.Replace(base, `aliases: ["Alpha Standard"]`, `aliases: ["É", ! Beta]`, 1) + mapping, false},
		{"non-specific tag on key", strings.Replace(base, "code: alpha", "! code: alpha", 1), false},
		{"non-specific tag on mapping", base + strings.Replace(mapping, "ocr:", "ocr: !", 1), false},
		{"quoted exclamation", strings.Replace(base, "name: Alpha", "name: '! Alpha'", 1) + mapping, true},
		{"anchor", strings.Replace(base, "name: Alpha", "name: &name Alpha", 1), false},
		{"alias", strings.NewReplacer("name: Alpha", "name: &name Alpha", "publisher: Example", "publisher: *name").Replace(base), false},
		{"merge", strings.Replace(base, "  - code: alpha", "  - &base\n    code: alpha", 1) + "  - <<: *base\n", false},
		{"duplicate OCR", base + mapping + mapping, false},
		{"duplicate subkey", base + mapping + "      source: alpha.pdf\n", false},
		{"null subfield", base + strings.Replace(mapping, "vision_terms: invented-vision", "vision_terms: null", 1), false},
		{"wrong checker recipe", base + strings.Replace(mapping, "framework-ocr-check-1", "other", 1), false},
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

func TestParse_RejectsUTF16Tag(t *testing.T) {
	text := strings.Replace(validRegistry(), "name: Alpha", "name: ! Alpha", 1)
	data := []byte{0xff, 0xfe}
	for _, c := range utf16.Encode([]rune(text)) {
		data = binary.LittleEndian.AppendUint16(data, c)
	}
	if _, err := Parse(strings.NewReader(string(data))); err == nil {
		t.Fatal("UTF-16 tagged registry accepted")
	}
}
