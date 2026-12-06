package adminportal

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHolds_FailClosed(t *testing.T) {
	cases := []struct {
		name, marker, content, reason string
		missing                       bool
	}{
		{name: "clear"},
		{name: "operator", marker: "operator-hold", content: "held\n", reason: "operator"},
		{name: "invalid", marker: "operator-hold", content: "invalid", reason: "holds"},
		{name: "unknown", marker: "unexpected", content: "held\n", reason: "holds"},
		{name: "missing", missing: true, reason: "holds"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.marker != "" {
				if err := os.WriteFile(filepath.Join(dir, tc.marker), []byte(tc.content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.missing {
				dir = filepath.Join(dir, "missing")
			}
			causes := readHolds(dir)
			if tc.reason == "" {
				if len(causes) != 0 {
					t.Fatalf("clear: %v", causes)
				}
			} else if len(causes) != 1 || !causes[tc.reason] {
				t.Fatalf("got %v, want %s", causes, tc.reason)
			}
		})
	}
}
