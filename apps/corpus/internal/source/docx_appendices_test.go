package source

import (
	"fmt"
	"strings"
	"testing"
)

func appendixRow(key, id, hash string) string {
	return fmt.Sprintf("- key: %q\n  number: '1/2025/X'\n  id: %q\n  file_sha256: %q\n  title: 'Synthetic appendix'\n  reviewed: 2024-02-29\n  body_recipe_sha256: '%s'\n  body_extract_sha256: '%s'\n", key, id, hash, strings.Repeat("b", 64), strings.Repeat("c", 64))
}

func TestParseDOCXAppendices_Registry(t *testing.T) {
	a := appendixRow("vn:vbpl:1", "first", strings.Repeat("a", 64))
	b := appendixRow("vn:vbpl:1", "second", strings.Repeat("d", 64))
	tests := []struct {
		name, input string
		valid       bool
	}{
		{"valid", a + b, true},
		{"empty list", "[]", true},
		{"duplicate identity", a + a, false},
		{"duplicate file", a + strings.Replace(b, strings.Repeat("d", 64), strings.Repeat("a", 64), 1), false},
		{"conflicting number", a + strings.Replace(b, "1/2025/X", "2/2025/X", 1), false},
		{"conflicting body", a + strings.Replace(b, strings.Repeat("b", 64), strings.Repeat("e", 64), 1), false},
		{"file bound to another document", a + strings.Replace(appendixRow("vn:vbpl:2", "second", strings.Repeat("a", 64)), "1/2025/X", "2/2025/X", 1), true},
		{"non-string title", strings.Replace(a, "'Synthetic appendix'", "123", 1), false},
		{"unsorted", b + a, false},
		{"bad date", strings.Replace(a, "2024-02-29", "2023-02-29", 1), false},
		{"bad hash", strings.Replace(a, strings.Repeat("a", 64), strings.Repeat("A", 64), 1), false},
		{"bad slug", strings.Replace(a, `"first"`, `"First"`, 1), false},
		{"reserved body id", strings.Replace(a, `"first"`, `"body"`, 1), false},
		{"unknown", a + "  other: value\n", false},
		{"duplicate field", a + "  title: duplicate\n", false},
		{"null", "null", false},
		{"alias", "- &a {key: value}\n- *a\n", false},
		{"trailing document", a + "---\n[]\n", false},
		{"over size", strings.Repeat(" ", 1<<20) + "[", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseDOCXAppendices([]byte(tt.input))
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v, error=%v", tt.valid, err)
			}
		})
	}
}

func TestParseDOCXAppendices_Bounds(t *testing.T) {
	for _, tc := range []struct {
		name         string
		docs, perDoc int
		valid        bool
	}{
		{"20 per document", 1, 20, true}, {"21 per document", 1, 21, false},
		{"1000 entries", 50, 20, true}, {"1001 entries", 51, 20, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data strings.Builder
			for d := 0; d < tc.docs; d++ {
				for n := 0; n < tc.perDoc; n++ {
					if tc.name == "1001 entries" && d == 50 && n == 1 {
						break
					}
					data.WriteString(appendixRow(fmt.Sprintf("vn:vbpl:%04d", d), fmt.Sprintf("id-%02d", n), fmt.Sprintf("%064x", d*20+n)))
				}
			}
			_, err := ParseDOCXAppendices([]byte(data.String()))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
	data := append([]byte("[]"), []byte(strings.Repeat(" ", (1<<20)-2))...)
	if _, err := ParseDOCXAppendices(data); err != nil {
		t.Fatalf("1 MiB: %v", err)
	}
	data = append(data, '[')
	if _, err := ParseDOCXAppendices(data); err == nil || !strings.Contains(err.Error(), "exceeds 1 MiB") {
		t.Fatalf("oversize error: %v", err)
	}
}
