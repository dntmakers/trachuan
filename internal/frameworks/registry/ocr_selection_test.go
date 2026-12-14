package registry

import (
	"encoding/binary"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"danny.vn/trachuan/internal/frameworks/parse"

	"gopkg.in/yaml.v3"
)

func TestParse_OCRPreparation(t *testing.T) {
	base := strings.NewReplacer("alpha.txt", "alpha.pdf", "role: text", "role: guide", "format: txt", "format: pdf").Replace(validRegistry())
	mapping := "    ocr:\n      schema_version: 1\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n"
	for _, tc := range []struct {
		name, input string
		ok          bool
	}{
		{"guide PDF", base + mapping, true},
		{"Vision recipe 2", base + strings.Replace(mapping, "framework-ocr-vision-1", "framework-ocr-vision-2", 1), true},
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
			_, err := ParseWithTable(strings.NewReader(tc.input), parse.Default())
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
	if _, err := ParseWithTable(strings.NewReader(string(data)), parse.Default()); err == nil {
		t.Fatal("UTF-16 tagged registry accepted")
	}
}

func TestParse_OCRCheckerList(t *testing.T) {
	base := strings.NewReplacer("alpha.txt", "alpha.pdf", "role: text", "role: guide", "format: txt", "format: pdf").Replace(validRegistry())
	prefix := "    ocr:\n      schema_version: 2\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      vision_terms: google-vision-2026-11-28\n      checkers:\n"
	claude := "        - checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n          checker_terms: claude-commercial-2026-11-28\n"
	openai := "        - checker_recipe: gpt-6-astra/high/framework-ocr-check-2\n          checker_terms: openai-api-standard-2026-11-29\n"
	agent := "        - checker_recipe: agent-sol/framework-ocr-check-agent-1\n          checker_terms: coding-agents-2026-11-30\n"
	for _, tc := range []struct {
		name, pairs string
		ok          bool
		want        []OCRChecker
	}{
		{"three providers", claude + openai + agent, true, []OCRChecker{{"claude-opus-5-5/high/framework-ocr-check-1", "claude-commercial-2026-11-28"}, {"gpt-6-astra/high/framework-ocr-check-2", "openai-api-standard-2026-11-29"}, {"agent-sol/framework-ocr-check-agent-1", "coding-agents-2026-11-30"}}},
		{"agent wrong terms", strings.Replace(agent, "coding-agents-2026-11-30", "other", 1), false, nil},
		{"ordered", claude + openai, true, []OCRChecker{{"claude-opus-5-5/high/framework-ocr-check-1", "claude-commercial-2026-11-28"}, {"gpt-6-astra/high/framework-ocr-check-2", "openai-api-standard-2026-11-29"}}},
		{"reverse", openai + claude, true, []OCRChecker{{"gpt-6-astra/high/framework-ocr-check-2", "openai-api-standard-2026-11-29"}, {"claude-opus-5-5/high/framework-ocr-check-1", "claude-commercial-2026-11-28"}}},
		{"single", claude, true, []OCRChecker{{"claude-opus-5-5/high/framework-ocr-check-1", "claude-commercial-2026-11-28"}}},
		{"duplicate provider", claude + claude, false, nil}, {"three", claude + openai + claude, false, nil}, {"unknown recipe", strings.Replace(claude, "framework-ocr-check-1", "unknown", 1), false, nil}, {"unknown terms", strings.Replace(claude, "claude-commercial-2026-11-28", "unknown", 1), false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, err := ParseWithTable(strings.NewReader(base+prefix+tc.pairs), parse.Default())
			if (err == nil) != tc.ok {
				t.Fatalf("error=%v", err)
			}
			if err == nil && !reflect.DeepEqual(reg.Frameworks[0].OCR.Checkers, tc.want) {
				t.Fatal("checker order changed")
			}
		})
	}
}

func TestParse_OCRLegacyRevalidation(t *testing.T) {
	base := strings.NewReplacer("alpha.txt", "alpha.pdf", "role: text", "role: guide", "format: txt", "format: pdf").Replace(validRegistry())
	mapping := "    ocr:\n      schema_version: 1\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: google-vision-2026-11-28\n      checker_terms: claude-commercial-2026-11-28\n"
	reg, err := ParseWithTable(strings.NewReader(base+mapping), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Frameworks[0].OCR.Checkers) != 1 || reg.Frameworks[0].OCR.Checkers[0].CheckerTerms != "claude-commercial-2026-11-28" {
		t.Fatal("missing legacy checker")
	}
	if err := reg.ValidateWithTable(parse.Default()); err != nil {
		t.Fatal(err)
	}
}

func TestParse_OCRRejectsMixedAndExtraCheckerFields(t *testing.T) {
	base := strings.NewReplacer("alpha.txt", "alpha.pdf", "role: text", "role: guide", "format: txt", "format: pdf").Replace(validRegistry())
	header := "    ocr:\n      schema_version: %s\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      vision_terms: google-vision-2026-11-28\n"
	pair := "      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      checker_terms: claude-commercial-2026-11-28\n"
	list := "      checkers:\n        - checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n          checker_terms: claude-commercial-2026-11-28\n"
	for _, tc := range []struct{ name, input string }{
		{"mixed", base + fmt.Sprintf(header, "1") + pair + list},
		{"extra checker field", base + fmt.Sprintf(header, "2") + list + "          extra: value\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseWithTable(strings.NewReader(tc.input), parse.Default()); err == nil {
				t.Fatal("accepted malformed checker")
			}
		})
	}
}

func TestParse_OCRCorrection(t *testing.T) {
	base := strings.NewReplacer("alpha.txt", "alpha.pdf", "role: text", "role: guide", "format: txt", "format: pdf").Replace(validRegistry())
	prefix := "    ocr:\n      schema_version: 3\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      vision_terms: google-vision-2026-11-28\n      checkers:\n        - checker_recipe: agent-sol/framework-ocr-check-agent-1\n          checker_terms: coding-agents-2026-11-30\n"
	pair := "        - checker_recipe: agent-sol/framework-ocr-check-corrected-1\n          checker_terms: coding-agents-2026-12-01\n"
	correction := "      correction:\n        recipe: agent-sol/framework-ocr-correct-1\n        terms: coding-agents-2026-12-01\n        checkers:\n" + pair
	for _, tc := range []struct {
		name, value string
		ok          bool
	}{
		{"valid", correction, true}, {"missing", "", false},
		{"extra", correction + "        extra: value\n", false},
		{"null correction", "      correction: null\n", false},
		{"checker mapping", strings.Replace(correction, "checkers:\n"+pair, "checkers: {}\n", 1), false},
		{"recipe wrong kind", strings.Replace(correction, "recipe: agent-sol/framework-ocr-correct-1", "recipe: []", 1), false},
		{"duplicate checker key", strings.Replace(correction, "          checker_terms: coding-agents-2026-12-01\n", "          checker_recipe: agent-sol/framework-ocr-check-corrected-1\n", 1), false},
		{"recheck wrong terms", strings.Replace(correction, "checker_terms: coding-agents-2026-12-01", "checker_terms: coding-agents-2026-11-30", 1), false},
		{"duplicate", correction + "        terms: coding-agents-2026-12-01\n", false},
		{"wrong recipe", strings.Replace(correction, "framework-ocr-correct-1", "wrong", 1), false},
		{"wrong terms", strings.Replace(correction, "coding-agents-2026-12-01", "coding-agents-2026-11-30", 1), false},
		{"api checker", strings.Replace(correction, pair, "        - checker_recipe: gpt-6-astra/high/framework-ocr-check-2\n          checker_terms: openai-api-standard-2026-11-29\n", 1), false},
		{"empty checkers", strings.Replace(correction, "checkers:\n"+pair, "checkers: []\n", 1), false},
		{"duplicate provider", correction + pair, false},
		{"unknown checker field", correction + "          extra: value\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, err := ParseWithTable(strings.NewReader(base+prefix+tc.value), parse.Default())
			if (err == nil) != tc.ok {
				t.Fatalf("Parse error = %v, want success %v", err, tc.ok)
			}
			if err == nil {
				data, err := yaml.Marshal(reg)
				if err != nil {
					t.Fatal(err)
				}
				again, err := ParseWithTable(strings.NewReader(string(data)), parse.Default())
				if err != nil || !reflect.DeepEqual(reg.Frameworks[0].OCR, again.Frameworks[0].OCR) {
					t.Fatalf("round trip error = %v", err)
				}
			}
		})
	}
	legacy := "    ocr:\n      schema_version: 1\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      vision_terms: google-vision-2026-11-28\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      checker_terms: claude-commercial-2026-11-28\n"
	for version, mapping := range map[string]string{"1": legacy, "2": strings.Replace(prefix, "schema_version: 3", "schema_version: 2", 1)} {
		if _, err := ParseWithTable(strings.NewReader(base+mapping), parse.Default()); err != nil {
			t.Errorf("version %s rejected: %v", version, err)
		}
		if _, err := ParseWithTable(strings.NewReader(base+mapping+correction), parse.Default()); err == nil {
			t.Errorf("version %s accepted correction", version)
		}
	}
}
