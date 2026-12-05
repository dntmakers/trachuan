package classify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFamilyArtifact_VerifiesManifestRecipeAndTaxonomy(t *testing.T) {
	r := articleRecipe(t).documentRecipe()
	dir := t.TempDir()
	if err := writeFamilies(dir, Submission{Recipe: r, Results: map[string]Outcome{"vn:vbpl:1": {Outcome: "ok", Codes: []string{"1.1"}}}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "families.json")
	f, hash, err := ReadFamilyArtifact(path, r.TaxonomyHash, articleNodes())
	if err != nil || f.RecipeHash != r.Hash() || len(hash) != 64 {
		t.Fatalf("artifact %+v hash %s error %v", f, hash, err)
	}
	if _, _, err = ReadFamilyArtifact(path, "wrong", articleNodes()); err == nil {
		t.Fatal("accepted taxonomy mismatch")
	}
	if err = os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = ReadFamilyArtifact(path, r.TaxonomyHash, articleNodes()); err == nil {
		t.Fatal("accepted tampering")
	}
}

func TestArticleArtifact_RejectsMalformedOutcomes(t *testing.T) {
	r := articleRecipe(t)
	for _, out := range []ArticleOutcome{{Outcome: "unknown"}, {Outcome: "too_long", Codes: []CodeConfidence{{"1.1", 0.9}}}, {Outcome: "ok", Codes: []CodeConfidence{{"1.1", 1.1}}}, {Outcome: "ok", Codes: []CodeConfidence{{"1.1", 0.9}, {"1.1", 0.8}}}} {
		dir := t.TempDir()
		a := ArticleArtifact{Version: 1, Recipe: r, RecipeHash: r.Hash(), TaxonomyHash: r.TaxonomyHash, FamiliesHash: r.Article.FamiliesHash, Articles: []ArticleRecord{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-1", Outcome: out}}}
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if err = writeOnce(filepath.Join(dir, "articles.json"), b); err != nil {
			t.Fatal(err)
		}
		if err = writeOnce(filepath.Join(dir, "MANIFEST.sha256"), []byte(digest(b)+"  articles.json\n")); err != nil {
			t.Fatal(err)
		}
		if _, err = ReadArticleArtifact(filepath.Join(dir, "articles.json"), r.TaxonomyHash, r.Article.FamiliesHash); err == nil {
			t.Fatalf("accepted malformed outcome %+v", out)
		}
	}
}

func TestArticleArtifact_BindsInputsAndRejectsTampering(t *testing.T) {
	r := articleRecipe(t)
	s := Submission{Recipe: r, Country: "vn", Release: "20990101", Items: []Item{{Key: "request", Article: &ArticleRequest{DocumentKey: "vn:vbpl:1", Articles: articleInputs(1, "")}, ArticleMeta: &ArticleMetadata{LabelsHash: r.TaxonomyHash, Skipped: []ArticleRecord{{DocumentKey: "vn:vbpl:2", Anchor: "dieu-2", Outcome: emptyArticle("too_long")}}}}}, Results: map[string]Outcome{"request": {Articles: map[string]ArticleOutcome{"dieu-1": {Outcome: "ok", Codes: []CodeConfidence{{"1.1", 0.9}}, Dropped: []string{"unknown"}}}}}}
	dir := t.TempDir()
	if err := writeArticles(dir, s); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "articles.json")
	a, err := ReadArticleArtifact(path, r.TaxonomyHash, r.Article.FamiliesHash)
	if err != nil || len(a.Articles) != 2 || a.RecipeHash != r.Hash() || a.LabelsHash != r.TaxonomyHash {
		t.Fatalf("artifact %+v error %v", a, err)
	}
	if _, err = ReadArticleArtifact(path, r.TaxonomyHash, "wrong"); err == nil {
		t.Fatal("accepted different families")
	}
}

func TestClassificationArtifacts_Version2BindTreeIdentity(t *testing.T) {
	document, err := NewRecipe("claude-haiku-5-5", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	treeHash := strings.Repeat("c", 64)
	document.Version = 2
	document.TaxonomyHash = treeHash
	families := FamilyArtifactV2{Version: 2, RecipeHash: document.Hash(), TaxonomyTreeSHA256: treeHash, Recipe: document, Documents: map[string]Outcome{"vn:vbpl:1": {Outcome: "ok", Codes: []string{"1.1"}}}}
	familyPath := writeClassificationJSON(t, "families.json", families)
	if _, _, err = ReadFamilyArtifactV2(familyPath, treeHash, articleNodes()); err != nil {
		t.Fatal(err)
	}
	if _, _, err = ReadFamilyArtifactV2(familyPath, strings.Repeat("d", 64), articleNodes()); err == nil {
		t.Fatal("accepted different tree identity")
	}
	article, err := NewArticleRecipe(document, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	artifactValue := ArticleArtifactV2{Version: 2, Recipe: article, RecipeHash: article.Hash(), TaxonomyTreeSHA256: treeHash, FamiliesHash: article.Article.FamiliesHash, Articles: []ArticleRecord{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-1", Outcome: ArticleOutcome{Outcome: "ok", Codes: []CodeConfidence{{"1.1", 0.9}}}}}}
	articlePath := writeClassificationJSON(t, "articles.json", artifactValue)
	if _, err = ReadArticleArtifactV2(articlePath, treeHash, artifactValue.FamiliesHash); err != nil {
		t.Fatal(err)
	}
}

func TestClassificationArtifactsV2_RejectMissingAndNullRequiredFields(t *testing.T) {
	document, err := NewRecipe("claude-haiku-5-5", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	document.Version = 2
	article, err := NewArticleRecipe(document, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		value  any
		fields []string
		read   func(string) error
	}{
		{"family", FamilyArtifactV2{Version: 2, RecipeHash: document.Hash(), TaxonomyTreeSHA256: document.TaxonomyHash, Recipe: document, Documents: map[string]Outcome{"vn:vbpl:1": {Outcome: "ok", Codes: []string{"1.1"}}}}, []string{"version", "recipe_hash", "taxonomy_tree_sha256", "recipe", "documents"}, func(path string) error {
			_, _, err := ReadFamilyArtifactV2(path, document.TaxonomyHash, articleNodes())
			return err
		}},
		{"article", ArticleArtifactV2{Version: 2, Country: "vn", Release: "20990101", Recipe: article, RecipeHash: article.Hash(), TaxonomyTreeSHA256: document.TaxonomyHash, FamiliesHash: article.Article.FamiliesHash, LabelsHash: strings.Repeat("c", 64), Articles: []ArticleRecord{}, DroppedAnchors: 0}, []string{"version", "country", "release", "recipe", "recipe_hash", "taxonomy_tree_sha256", "families_sha256", "labels_sha256", "articles", "dropped_anchors"}, func(path string) error {
			_, err := ReadArticleArtifactV2(path, document.TaxonomyHash, article.Article.FamiliesHash)
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.read(writeClassificationJSON(t, tc.name+".json", json.RawMessage(raw))); err != nil {
				t.Fatalf("valid artifact: %v", err)
			}
			for _, field := range tc.fields {
				for _, mode := range []string{"omitted", "null"} {
					t.Run(field+"/"+mode, func(t *testing.T) {
						var fields map[string]json.RawMessage
						if err := json.Unmarshal(raw, &fields); err != nil {
							t.Fatal(err)
						}
						if mode == "omitted" {
							delete(fields, field)
						} else {
							fields[field] = json.RawMessage("null")
						}
						if err := tc.read(writeClassificationJSON(t, tc.name+".json", fields)); err == nil {
							t.Fatalf("accepted %s %s", mode, field)
						}
					})
				}
			}
		})
	}
}

func writeClassificationJSON(t *testing.T, name string, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err = writeOnce(path, raw); err != nil {
		t.Fatal(err)
	}
	if err = writeOnce(filepath.Join(dir, "MANIFEST.sha256"), []byte(digest(raw)+"  "+name+"\n")); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFamilyArtifact_LegacyPromptReadableButNotRunnable(t *testing.T) {
	r := articleRecipe(t).documentRecipe()
	r.Provider = ""
	r.PromptVersion = 1
	dir := t.TempDir()
	if err := writeFamilies(dir, Submission{Recipe: r, Results: map[string]Outcome{"vn:vbpl:1": {Outcome: "ok", Codes: []string{"1.1"}}}}); err != nil {
		t.Fatal(err)
	}
	f, hash, err := ReadFamilyArtifact(filepath.Join(dir, "families.json"), r.TaxonomyHash, articleNodes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = NewArticleRecipe(f.Recipe, hash); err == nil {
		t.Fatal("historical document recipe accepted for new work")
	}
}

func TestHistoricalArtifacts_AcceptedForScoring(t *testing.T) {
	r := articleRecipe(t)
	r.Provider = ""
	r.PromptVersion = 1
	r.Article.SourceRecipeHash = r.documentRecipe().Hash()
	dir := t.TempDir()
	if err := writeFamilies(dir, Submission{Recipe: r.documentRecipe(), Results: map[string]Outcome{"vn:vbpl:1": {Outcome: "ok", Codes: []string{"1.1"}}}}); err != nil {
		t.Fatal(err)
	}
	_, _, err := ReadFamilyArtifactForScore(filepath.Join(dir, "families.json"), r.TaxonomyHash, articleNodes())
	if err != nil {
		t.Fatal(err)
	}
	a := ArticleArtifact{Version: 1, Recipe: r, RecipeHash: r.Hash(), TaxonomyHash: r.TaxonomyHash, FamiliesHash: r.Article.FamiliesHash, Articles: []ArticleRecord{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-1", Outcome: ArticleOutcome{Outcome: "ok", Codes: []CodeConfidence{{"1.1", 0.9}}}}}}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	articleDir := t.TempDir()
	if err = writeOnce(filepath.Join(articleDir, "articles.json"), b); err != nil {
		t.Fatal(err)
	}
	if err = writeOnce(filepath.Join(articleDir, "MANIFEST.sha256"), []byte(digest(b)+"  articles.json\n")); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadArticleArtifactForScore(filepath.Join(articleDir, "articles.json"), r.TaxonomyHash, r.Article.FamiliesHash); err != nil {
		t.Fatal(err)
	}
}
