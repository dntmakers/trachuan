package registry

import (
	"os"
	"strings"
	"testing"
)

func TestOCRCaps_ApprovedEdition(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.OCRCaps) != 1 {
		t.Fatalf("got %d cap records", len(reg.OCRCaps))
	}
	approved, err := reg.OCRCapFor("tcvn14423", "2025", "29e90f480e2cf2e2a7e0acd9559e62f6c79e8ca03f435426ecf1adcf08660932")
	if err != nil || approved.VisionRequests != 48 || approved.ClaudeUSD != "4.64" {
		t.Fatalf("approved cap=%+v error=%v", approved, err)
	}
	if _, lookupErr := reg.OCRCapFor("tcvn14423", "2025", strings.Repeat("0", 64)); lookupErr == nil {
		t.Fatal("accepted unapproved source")
	}
	for _, tc := range []struct{ from, to string }{
		{"vision_requests: 48", "vision_requests: 0"},
		{"claude_usd: '4.64'", "claude_usd: '4.641'"},
		{"approved_on: '2026-11-28'\n    vision_requests", "approved_on: invalid\n    vision_requests"},
		{"source_sha256: 29e90f480e2cf2e2a7e0acd9559e62f6c79e8ca03f435426ecf1adcf08660932", "source_sha256: invalid"},
	} {
		changed := strings.Replace(string(data), tc.from, tc.to, 1)
		if changed == string(data) {
			t.Fatalf("missing fixture %s", tc.from)
		}
		if _, err := Parse(strings.NewReader(changed)); err == nil {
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
			input := strings.Replace(string(data), "claude_usd: '4.64'", tc.replacement, 1)
			reg, err := Parse(strings.NewReader(input))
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
