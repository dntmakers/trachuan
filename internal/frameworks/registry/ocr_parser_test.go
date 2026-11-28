package registry

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func TestParse_OCRParser(t *testing.T) {
	sha := strings.Repeat("a", 64)
	entry := parse.PDFParser{Revision: "1", SourceSHA: sha, Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}
	table := parse.Table{"invented": entry}
	base := strings.NewReplacer("alpha.txt", "alpha.pdf", "format: txt", "format: pdf", "parser: \"\"", "parser: invented\n    parse_source: alpha.pdf").Replace(validRegistry())
	twoSources := strings.Replace(base, "    parser: invented", "      - path: other.pdf\n        sha256: "+strings.Repeat("b", 64)+"\n        size: 1\n        role: text\n        format: pdf\n    parser: invented", 1)
	invalid := entry
	invalid.Parse = nil
	mapping := "    ocr:\n      schema_version: 1\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n"
	for _, tc := range []struct {
		name, input string
		table       parse.Table
		ok          bool
	}{
		{"matching", base + mapping, table, true},
		{"missing OCR", base, table, false},
		{"guide", strings.Replace(base, "role: text", "role: guide", 1) + mapping, table, false},
		{"different source", twoSources + strings.Replace(mapping, "source: alpha.pdf", "source: other.pdf", 1), table, false},
		{"invalid parser without source or OCR", strings.Replace(base, "    parse_source: alpha.pdf\n", "", 1), parse.Table{"invented": invalid}, false},
		{"layout parser", base + mapping, parse.Table{"invented": {Revision: "1", SourceSHA: sha, Role: "text", Format: "pdf", Layout: true, Parse: entry.Parse}}, false},
		{"mixed capability", base + mapping, parse.Table{"invented": {Revision: "1", SourceSHA: sha, Role: "text", Format: "pdf", Layout: true, OCRPages: true, Parse: entry.Parse}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseWithTable(strings.NewReader(tc.input), tc.table)
			if (err == nil) != tc.ok {
				t.Fatalf("Parse error = %v, want success %v", err, tc.ok)
			}
		})
	}
}
