package build

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func syntheticReference(articles []taxonomy.LabelArticle) taxonomy.FrozenLabels {
	return taxonomy.FrozenLabels{Country: "vn", Release: "20990101_1", Seed: 3, DrawRule: taxonomy.AdjudicatedDrawRule, Labeler: "synthetic-labeler", Articles: articles}
}

func writeReference(t *testing.T, dir string, labels taxonomy.FrozenLabels) []byte {
	t.Helper()
	data, err := json.Marshal(labels)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "taxonomy-inheritance.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return data
}

func oneReferenceArticle(anchor string) []taxonomy.LabelArticle {
	return []taxonomy.LabelArticle{{Key: "vn:vbpl:2", Anchor: anchor, OwnTextSHA256: taxonomy.OwnTextSHA256("synthetic"), Codes: []string{"1.1.c1"}}}
}

func TestInheritanceReference_AbsenceIsEmptyDigest(t *testing.T) {
	dir := t.TempDir()
	input, err := TaxonomyInput{}.WithInheritanceReference(os.DirFS(dir), "taxonomy-inheritance.json")
	if err != nil {
		t.Fatal(err)
	}
	if input.InheritanceReferenceSHA256() != "" || !input.inheritance.loaded || input.inheritance.present {
		t.Fatalf("absent reference: %+v", input.inheritance)
	}
	if err = input.pinned(); err != nil {
		t.Fatal(err)
	}
	writeReference(t, dir, syntheticReference(oneReferenceArticle("dieu-1")))
	if err = input.pinned(); err == nil {
		t.Fatal("accepted a reference that appeared after load")
	}
}

func TestInheritanceReference_PinnedBytes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, dir string)
	}{
		{"changed", func(t *testing.T, dir string) {
			writeReference(t, dir, syntheticReference(oneReferenceArticle("dieu-2")))
		}},
		{"removed", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "taxonomy-inheritance.json")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			data := writeReference(t, dir, syntheticReference(oneReferenceArticle("dieu-1")))
			input, err := TaxonomyInput{}.WithInheritanceReference(os.DirFS(dir), "taxonomy-inheritance.json")
			if err != nil {
				t.Fatal(err)
			}
			if input.InheritanceReferenceSHA256() != hashBytes(data) || len(input.inheritance.labels.Articles) != 1 {
				t.Fatalf("reference: %+v", input.inheritance)
			}
			if err = input.pinned(); err != nil {
				t.Fatal(err)
			}
			tc.change(t, dir)
			if err = input.pinned(); err == nil {
				t.Fatal("accepted changed reference bytes")
			}
			if err = input.inheritance.pinned(); err == nil {
				t.Fatal("admission recheck accepted changed reference bytes")
			}
		})
	}
}

func TestInheritanceReference_DigestFollowsBytes(t *testing.T) {
	digests := map[string]bool{}
	for i := 1; i <= 2; i++ {
		dir := t.TempDir()
		writeReference(t, dir, syntheticReference(oneReferenceArticle(fmt.Sprintf("dieu-%d", i))))
		input, err := TaxonomyInput{}.WithInheritanceReference(os.DirFS(dir), "taxonomy-inheritance.json")
		if err != nil {
			t.Fatal(err)
		}
		digests[input.InheritanceReferenceSHA256()] = true
	}
	if len(digests) != 2 || digests[""] {
		t.Fatalf("digests: %v", digests)
	}
}

func TestInheritanceReference_RejectsUnreadableOrInvalid(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "directory.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "invalid.json"), []byte(`{"articles":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"directory.json", "invalid.json"} {
		if _, err := (TaxonomyInput{}).WithInheritanceReference(os.DirFS(dir), name); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
}

func TestInheritanceReference_NotLoadedIsNotPinned(t *testing.T) {
	if err := (inheritanceReference{}).pinned(); err != nil {
		t.Fatal(err)
	}
}
