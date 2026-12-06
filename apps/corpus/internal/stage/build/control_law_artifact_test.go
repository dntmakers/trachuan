package build

import (
	"os"
	"path/filepath"
	"testing"
)

func TestControlLawArtifact_Accepted(t *testing.T) {
	dir := t.TempDir()
	if e := os.WriteFile(filepath.Join(dir, knowledgeFileName), []byte(knowledgeControlLaw), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, knowledgeReportName), []byte("[]"), 0600); e != nil {
		t.Fatal(e)
	}
	_, err := knowledgeArtifactHash("vn", dir, "knowledge/1")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
}
