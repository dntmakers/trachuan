package registry

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"gopkg.in/yaml.v3"
)

func TestOCRCaps_ApprovedEdition(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := ParseWithTable(strings.NewReader(string(data)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.OCRCaps) != 1 {
		t.Fatalf("got %d cap records", len(reg.OCRCaps))
	}
	approved, err := reg.OCRCapFor("tcvn14423", "2025", "29e90f480e2cf2e2a7e0acd9559e62f6c79e8ca03f435426ecf1adcf08660932", parse.Default())
	if err != nil || approved.VisionRequests != 48 || approved.CheckerUSD != "4.64" {
		t.Fatalf("approved cap=%+v error=%v", approved, err)
	}
	if _, lookupErr := reg.OCRCapFor("tcvn14423", "2025", strings.Repeat("0", 64), parse.Default()); lookupErr == nil {
		t.Fatal("accepted unapproved source")
	}
	for _, tc := range []struct{ from, to string }{
		{"vision_requests: 48", "vision_requests: 0"},
		{"checker_usd: '4.64'", "checker_usd: '4.641'"},
		{"approved_on: '2026-11-28'\n    vision_requests", "approved_on: invalid\n    vision_requests"},
		{"source_sha256: 29e90f480e2cf2e2a7e0acd9559e62f6c79e8ca03f435426ecf1adcf08660932", "source_sha256: invalid"},
	} {
		changed := strings.Replace(string(data), tc.from, tc.to, 1)
		if changed == string(data) {
			t.Fatalf("missing fixture %s", tc.from)
		}
		if _, err := ParseWithTable(strings.NewReader(changed), parse.Default()); err == nil {
			t.Errorf("accepted %s", tc.to)
		}
	}
}

func TestOCRCaps_CheckerAndLegacyShapes(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, replacement string
		ok                bool
	}{
		{"legacy", "claude_usd: '4.64'", true},
		{"checker", "checker_usd: '4.64'", true},
		{"both", "checker_usd: '4.64'\n    claude_usd: '4.64'", false},
		{"neither", "", false},
		{"both with null", "checker_usd: null\n    claude_usd: '4.64'", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.Replace(string(data), "checker_usd: '4.64'", tc.replacement, 1)
			reg, err := ParseWithTable(strings.NewReader(input), parse.Default())
			if (err == nil) != tc.ok {
				t.Fatalf("Parse error %v", err)
			}
			if err == nil {
				if amount, err := reg.OCRCaps[0].ClaudeMicroUSD(); err != nil || amount != 4640000 {
					t.Fatalf("amount=%d err=%v", amount, err)
				}
			}
		})
	}
}

func TestRegistry_OCRYAMLRoundTrip(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	original := string(data)
	v1 := "    schema_version: 1\n    source: tcvn/tcvn-14423-2025.pdf\n    vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n    checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n    vision_terms: google-vision-2026-11-28\n    checker_terms: claude-commercial-2026-11-28"
	v2 := "    schema_version: 2\n    source: tcvn/tcvn-14423-2025.pdf\n    vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n    vision_terms: google-vision-2026-11-28\n    checkers:\n      - checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n        checker_terms: claude-commercial-2026-11-28\n      - checker_recipe: gpt-6-astra/high/framework-ocr-check-2\n        checker_terms: openai-api-standard-2026-11-29\n      - checker_recipe: agent-sol/framework-ocr-check-agent-1\n        checker_terms: coding-agents-2026-11-30"
	v3 := strings.Replace(v2, "schema_version: 2", "schema_version: 3", 1) + "\n    correction:\n      recipe: agent-sol/framework-ocr-correct-1\n      terms: coding-agents-2026-12-01\n      checkers:\n        - checker_recipe: agent-sol/framework-ocr-check-corrected-1\n          checker_terms: coding-agents-2026-12-01"
	if !strings.Contains(original, v3) {
		t.Fatal("missing v3 fixture")
	}
	legacy := strings.Replace(original, "checker_usd: '4.64'", "claude_usd: '4.64'", 1)
	for _, tc := range []struct{ name, input string }{
		{"v1 legacy cap", strings.Replace(legacy, v3, v1, 1)},
		{"v1 checker cap", strings.Replace(original, v3, v1, 1)},
		{"v2 legacy cap", strings.Replace(legacy, v3, v2, 1)},
		{"v2 checker cap", strings.Replace(original, v3, v2, 1)},
		{"v3 legacy cap", legacy},
		{"v3 checker cap", original},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, err := ParseWithTable(strings.NewReader(tc.input), parse.Default())
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := yaml.Marshal(reg)
			if err != nil {
				t.Fatal(err)
			}
			round, err := ParseWithTable(strings.NewReader(string(encoded)), reg.ParserTable)
			if err != nil {
				t.Fatalf("parse marshaled registry: %v", err)
			}
			if !reflect.DeepEqual(reg, round) {
				t.Fatal("registry changed after round trip")
			}
		})
	}
}
