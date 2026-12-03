//go:build integration

package lawinput

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRestoreProof_StandaloneIncompleteDocumentProjectsWithoutBaseline(t *testing.T) {
	ctx := context.Background()
	f := buildSyntheticLawDump(t)
	v9, _ := f.verified(t)

	tempDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := RestoreConfig{
		BuilderURL:  f.builder.URL,
		BuilderRole: f.builder.Role,
		Template:    f.builder.Template,
		PgRestore:   f.pgRestore,
		TempDir:     tempDir,
	}

	res, err := Restore(ctx, v9, []Target{{DocumentKey: "vn:vbpl:6", Anchor: "dieu-1"}}, cfg)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(res.Projection.Targets) != 1 {
		t.Fatalf("expected 1 projected target, got %d", len(res.Projection.Targets))
	}
	pt := res.Projection.Targets[0]
	if pt.DocumentKey != "vn:vbpl:6" || pt.Anchor != "dieu-1" {
		t.Fatalf("unexpected target key: %+v", pt)
	}
	if !pt.Document.Present || pt.Document.TextComplete || pt.Document.BaselineServed || pt.Document.TextSource != "source_tree" {
		t.Fatalf("expected standalone incomplete document without baseline_served, got %+v", pt.Document)
	}
	if !pt.Present || pt.Heading != "Incomplete Heading" || pt.OwnText != "Standalone incomplete document text." || pt.TargetAmbiguous || pt.AnchorAmbiguous || pt.OwnTextAmbiguous {
		t.Fatalf("unexpected projected provision: %+v", pt)
	}
	if leftovers, readErr := os.ReadDir(tempDir); readErr != nil || len(leftovers) != 0 {
		t.Fatalf("leftover files in TempDir: %v %v", leftovers, readErr)
	}
	assertNoLeakedScratchDatabases(t, f.admin, f.builder.Role, f.builder.Template, nil)
}
