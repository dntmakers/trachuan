package releaseverify

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPolicy_AcceptsEveryReleasedPolicy(t *testing.T) {
	paths, err := filepath.Glob("../../deploy/testdata/policies/released/v*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) < 3 {
		t.Fatalf("expected at least three released policies, found %d", len(paths))
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parsePolicy(data); err != nil {
				t.Fatal(err)
			}
		})
	}
}
