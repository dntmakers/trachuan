package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorrectionPublish_Layout(t *testing.T) {
	t.Parallel()
	s, work, _, files := testBundleStore(t)
	key, run := strings.Repeat("e", 64), strings.Repeat("a", 32)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	vision, err := readBundle(work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	recipe, digest, err := encodeCorrectionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	batches, findings, err := encodeCorrectionBatches(run, vision, strings.Repeat("b", 64), digest, "terms", strings.Repeat("c", 64), []checkFinding{{Page: 1, Kind: "date", OCR: "a", PDF: "b", Note: strings.Repeat("n", 1024*1024+1), AffectsStructure: "no"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishCorrection(run, key, vision, vision.Pages, recipe, batches, findings); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(work, "ocr", "correction", run)
	for _, name := range []string{"recipe.json", "instruction.txt", "schema.json", "edition.json", "batches.json", "handoff.json", "batches/1/1.jpg", "batches/1/1.txt", "batches/1/findings.json", "batches/1/binding.json", "batches/1/reply.json"} {
		st, e := os.Stat(filepath.Join(root, name))
		if e != nil || st.Mode().Perm() != 0600 {
			t.Fatalf("%s: %v", name, e)
		}
	}
	if err = s.publishCorrection(run, key, vision, vision.Pages, recipe, batches, findings); err == nil {
		t.Fatal("replaced run")
	}
	if err = ensureCorrectionRunUnused(s.ledger, run); err == nil {
		t.Fatal("accepted used run ID")
	}
}
