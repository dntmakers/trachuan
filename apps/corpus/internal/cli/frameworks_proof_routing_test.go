package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestProof_RoutingUsesFirstNonFlag(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"proof"}, true},
		{[]string{"--help", "proof"}, true},
		{[]string{"--", "proof"}, true},
		{[]string{"--input", "proof"}, true},
		{[]string{"import-titles", "--input", "proof"}, false},
		{[]string{"build", "proof"}, false},
		{[]string{"invented", "proof"}, false},
		{[]string{"", "proof"}, false},
		{[]string{"--help", "ordinary", "proof"}, false},
		{[]string{"--help"}, false},
	} {
		if got := IsFrameworksProof(tc.args); got != tc.want {
			t.Errorf("IsFrameworksProof(%q) = %t; want %t", tc.args, got, tc.want)
		}
	}
}

func TestProof_TitleFilenameRemainsOrdinary(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", filepath.Join(root, "source"))
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	for _, dir := range []string{"sources", "source/trachuan"} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	catalog := []byte(`{"catalog":{"groups":[{"id":"aa","title":"invented"}]}}`)
	if err := os.WriteFile("source/catalog.json", catalog, 0600); err != nil {
		t.Fatal(err)
	}
	registry := fmt.Sprintf("frameworks:\n  - code: fw-alpha\n    version: v1\n    name: Invented\n    publisher: Invented\n    language: en\n    access: licensed\n    ordinal: 1\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 1\n    files:\n      - path: catalog.json\n        sha256: %x\n        size: %d\n        role: catalog\n        format: json\n", sha256.Sum256(catalog), len(catalog))
	if err := os.WriteFile("sources/frameworks.yaml", []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	input := []byte("framework_code,version_label,citation_norm,title\nfw-alpha,v1,AA,New\n")
	if err := os.WriteFile("proof", input, 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	if status := Run(context.Background(), []string{"frameworks", "import-titles", "--input", "proof"}, &out, &errout); status != 0 {
		t.Fatalf("import status %d: %q %q", status, out.String(), errout.String())
	}
	data, err := os.ReadFile("source/trachuan/titles.csv")
	if err != nil || !bytes.Contains(data, []byte("fw-alpha,v1,AA,New")) {
		t.Fatalf("titles not imported: %q %v", data, err)
	}
}
