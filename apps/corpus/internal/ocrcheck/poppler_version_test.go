package ocrcheck

import "testing"

func TestPopplerVersion_ParsesExactToolHeader(t *testing.T) {
	for _, tc := range []struct{ input, tool, want string }{
		{"pdfinfo version 26.11.0\nCopyright\n", "pdfinfo", "26.11.0"},
		{"pdftoppm version 26.11.0\n", "pdftoppm", "26.11.0"},
		{"pdfinfo version 26.11.0-extra\n", "pdfinfo", ""},
		{"other version 26.11.0\n", "pdfinfo", ""},
	} {
		got, _ := parsePopplerVersion(tc.input, tc.tool)
		if got != tc.want {
			t.Fatalf("%q: got %q want %q", tc.input, got, tc.want)
		}
	}
}
