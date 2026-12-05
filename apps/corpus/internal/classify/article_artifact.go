package classify

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
)

type FamilyArtifact struct {
	Version      int                `json:"version"`
	RecipeHash   string             `json:"recipe_hash"`
	TaxonomyHash string             `json:"taxonomy_hash"`
	Recipe       Recipe             `json:"recipe"`
	Documents    map[string]Outcome `json:"documents"`
	Selection    *DocumentSelection `json:"selection,omitempty"`
}

type ArticleMetadata struct {
	LabelsHash      string           `json:"labels_sha256"`
	Skipped         []ArticleRecord  `json:"skipped"`
	InputHash       string           `json:"input_sha256,omitempty"`
	CountedRequests map[string]int64 `json:"counted_requests,omitempty"`
}

type ArticleArtifact struct {
	Version        int             `json:"version"`
	Country        string          `json:"country"`
	Release        string          `json:"release"`
	Recipe         Recipe          `json:"recipe"`
	RecipeHash     string          `json:"recipe_hash"`
	TaxonomyHash   string          `json:"taxonomy_hash"`
	FamiliesHash   string          `json:"families_sha256"`
	LabelsHash     string          `json:"labels_sha256"`
	Articles       []ArticleRecord `json:"articles"`
	DroppedAnchors int             `json:"dropped_anchors"`
	InputHash      string          `json:"input_sha256,omitempty"`
	Settled        bool            `json:"settled,omitempty"`
}

func readArtifact(path string, dst any) (string, error) {
	dir, name := filepath.Dir(path), filepath.Base(path)
	if _, err := artifact.VerifyFiles(dir, name); err != nil {
		return "", fmt.Errorf("verify classification artifact: %w", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read classification artifact: %w", err)
	}
	if err = validateRetainedJSON(b, dst); err != nil {
		return "", fmt.Errorf("decode classification artifact: %w", err)
	}
	if err = json.Unmarshal(b, dst); err != nil {
		return "", fmt.Errorf("decode classification artifact: %w", err)
	}
	return digest(b), nil
}

func ReadFamilyArtifact(path, taxonomyHash string, nodes []Node) (FamilyArtifact, string, error) {
	return readFamilyArtifact(path, taxonomyHash, nodes, true)
}

func ReadFamilyArtifactForScore(path, taxonomyHash string, nodes []Node) (FamilyArtifact, string, error) {
	return readFamilyArtifact(path, taxonomyHash, nodes, true)
}

func readFamilyArtifact(path, taxonomyHash string, nodes []Node, historical bool) (FamilyArtifact, string, error) {
	var f FamilyArtifact
	hash, err := readArtifact(path, &f)
	if err != nil {
		return f, "", err
	}
	if f.Version != 1 || f.Recipe.Version != 1 || f.Recipe.validate(historical) != nil || f.Recipe.Article != nil || f.Recipe.Hash() != f.RecipeHash || f.TaxonomyHash != taxonomyHash || f.Recipe.TaxonomyHash != taxonomyHash || len(f.Documents) == 0 {
		return f, "", fmt.Errorf("families artifact recipe or taxonomy mismatch")
	}
	if err = validateFamilyOutcomes(f, nodes); err != nil {
		return f, "", err
	}
	return f, hash, nil
}

func ReadArticleArtifact(path, taxonomyHash, familiesHash string) (ArticleArtifact, error) {
	return readArticleArtifact(path, taxonomyHash, familiesHash, false)
}

func ReadArticleArtifactForScore(path, taxonomyHash, familiesHash string) (ArticleArtifact, error) {
	return readArticleArtifact(path, taxonomyHash, familiesHash, true)
}

func readArticleArtifact(path, taxonomyHash, familiesHash string, historical bool) (ArticleArtifact, error) {
	var a ArticleArtifact
	if _, err := readArtifact(path, &a); err != nil {
		return a, err
	}
	return a, validateArticleArtifact(a, taxonomyHash, familiesHash, historical)
}

func validateArticleArtifact(a ArticleArtifact, taxonomyHash, familiesHash string, historical bool) error {
	if a.Version != 1 || a.Recipe.Version != 1 || a.Recipe.validate(historical) != nil || a.Recipe.Article == nil || a.RecipeHash != a.Recipe.Hash() || a.TaxonomyHash != taxonomyHash || a.Recipe.TaxonomyHash != taxonomyHash || a.FamiliesHash != familiesHash || a.Recipe.Article.FamiliesHash != familiesHash {
		return fmt.Errorf("articles artifact recipe, taxonomy or families mismatch")
	}
	return validateArticleRecords(a)
}

func validateArticleRecords(a ArticleArtifact) error {
	seen := map[string]bool{}
	for _, record := range a.Articles {
		key := record.DocumentKey + "/" + record.Anchor
		if record.DocumentKey == "" || record.Anchor == "" || seen[key] {
			return fmt.Errorf("invalid or duplicate article artifact identity")
		}
		seen[key] = true
		if err := validateArticleOutcome(record.Outcome); err != nil {
			return err
		}
		if a.Recipe.Article.Step == 2 {
			out := record.Outcome
			if out.FailedFamilies == nil || out.Outcome == "too_long" || (out.Outcome == "no_family" && *out.FailedFamilies != 0) {
				return fmt.Errorf("invalid final article family failure count or outcome")
			}
		}
	}
	return nil
}

func validateArticleOutcome(out ArticleOutcome) error {
	if out.FailedFamilies != nil && *out.FailedFamilies < 0 {
		return fmt.Errorf("negative failed family count")
	}
	switch out.Outcome {
	case "ok":
	case "no_family", "too_long", "invalid_response":
		if len(out.Codes) > 0 {
			return fmt.Errorf("failed article artifact outcome carries codes")
		}
	default:
		return fmt.Errorf("unknown article artifact outcome")
	}
	seen := map[string]bool{}
	for _, code := range out.Codes {
		if code.Code == "" || seen[code.Code] || math.IsNaN(code.Confidence) || math.IsInf(code.Confidence, 0) || code.Confidence < 0 || code.Confidence > 1 {
			return fmt.Errorf("invalid article artifact code or confidence")
		}
		seen[code.Code] = true
	}
	return nil
}

func renderArticleArtifact(s Submission) (ArticleArtifact, error) {
	if s.Recipe.Article == nil {
		return ArticleArtifact{}, fmt.Errorf("article recipe is required")
	}
	a := ArticleArtifact{Version: 1, Country: s.Country, Release: s.Release, Recipe: s.Recipe, RecipeHash: s.Recipe.Hash(), TaxonomyHash: s.Recipe.TaxonomyHash, FamiliesHash: s.Recipe.Article.FamiliesHash, Articles: []ArticleRecord{}}
	if s.Recipe.Article.Step != 0 {
		if !s.Settled && s.ReserveMicroUSD != 0 {
			return ArticleArtifact{}, fmt.Errorf("article submission has not settled")
		}
		a.Settled = true
	}
	for _, item := range s.Items {
		a.DroppedAnchors += s.Results[item.Key].DroppedAnchors
		if item.ArticleMeta != nil {
			a.LabelsHash = item.ArticleMeta.LabelsHash
			a.InputHash = item.ArticleMeta.InputHash
			a.Articles = append(a.Articles, item.ArticleMeta.Skipped...)
		}
		if item.Article == nil {
			continue
		}
		for _, article := range item.Article.Articles {
			out, ok := s.Results[item.Key].Articles[article.Anchor]
			if !ok {
				out = emptyArticle("invalid_response")
			}
			if s.Recipe.Article.Step == 2 && out.Outcome != "ok" {
				failed := 1
				out.FailedFamilies = &failed
			}
			a.Articles = append(a.Articles, ArticleRecord{item.Article.DocumentKey, article.Anchor, out})
		}
	}
	if s.Recipe.Article.Step == 2 {
		a.Articles = mergeArticleFamilies(a.Articles)
	}
	sort.Slice(a.Articles, func(i, j int) bool {
		if a.Articles[i].DocumentKey != a.Articles[j].DocumentKey {
			return a.Articles[i].DocumentKey < a.Articles[j].DocumentKey
		}
		return a.Articles[i].Anchor < a.Articles[j].Anchor
	})
	return a, nil
}

func validateFamilyOutcomes(f FamilyArtifact, nodes []Node) error {
	for key, out := range f.Documents {
		if key == "" || len(out.Codes) > f.Recipe.F || (out.Outcome != "ok" && out.Outcome != "no_family" && out.Outcome != "invalid_response") || (out.Outcome == "ok") != (len(out.Codes) > 0) {
			return fmt.Errorf("invalid family artifact outcome")
		}
		seen := map[string]bool{}
		for _, code := range out.Codes {
			if seen[code] {
				return fmt.Errorf("duplicate family artifact code")
			}
			seen[code] = true
		}
		if _, err := allowedNodes(out.Codes, nodes); err != nil {
			return err
		}
	}
	return nil
}

type FamilyArtifactV2 struct {
	Version            int                `json:"version"`
	RecipeHash         string             `json:"recipe_hash"`
	TaxonomyTreeSHA256 string             `json:"taxonomy_tree_sha256"`
	Recipe             Recipe             `json:"recipe"`
	Documents          map[string]Outcome `json:"documents"`
	Selection          *DocumentSelection `json:"selection,omitempty"`
}

type ArticleArtifactV2 struct {
	Version            int             `json:"version"`
	Country            string          `json:"country"`
	Release            string          `json:"release"`
	Recipe             Recipe          `json:"recipe"`
	RecipeHash         string          `json:"recipe_hash"`
	TaxonomyTreeSHA256 string          `json:"taxonomy_tree_sha256"`
	FamiliesHash       string          `json:"families_sha256"`
	LabelsHash         string          `json:"labels_sha256"`
	Articles           []ArticleRecord `json:"articles"`
	DroppedAnchors     int             `json:"dropped_anchors"`
	InputHash          string          `json:"input_sha256,omitempty"`
	Settled            bool            `json:"settled,omitempty"`
}

func ReadFamilyArtifactV2(path, treeHash string, nodes []Node) (FamilyArtifactV2, string, error) {
	var f FamilyArtifactV2
	hash, err := readArtifact(path, &f)
	if err != nil {
		return f, "", err
	}
	if f.Version != 2 || f.Recipe.Version != 2 || f.TaxonomyTreeSHA256 != treeHash || f.Recipe.TaxonomyHash != treeHash || f.Recipe.validate(false) != nil || f.Recipe.Article != nil || f.Recipe.Hash() != f.RecipeHash || len(f.Documents) == 0 {
		return f, "", fmt.Errorf("families artifact recipe or tree identity mismatch")
	}
	legacyShape := FamilyArtifact{Version: 1, RecipeHash: f.RecipeHash, TaxonomyHash: treeHash, Recipe: f.Recipe, Documents: f.Documents, Selection: f.Selection}
	if err = validateFamilyOutcomes(legacyShape, nodes); err != nil {
		return f, "", err
	}
	return f, hash, nil
}

func ReadFamilyArtifactV2ForScore(path, treeHash string, nodes []Node) (FamilyArtifactV2, string, error) {
	return ReadFamilyArtifactV2(path, treeHash, nodes)
}

func ReadArticleArtifactV2(path, treeHash, familiesHash string) (ArticleArtifactV2, error) {
	var a ArticleArtifactV2
	if _, err := readArtifact(path, &a); err != nil {
		return a, err
	}
	if a.Version != 2 || a.Recipe.Version != 2 || a.Recipe.validate(false) != nil || a.Recipe.Article == nil || a.RecipeHash != a.Recipe.Hash() || a.TaxonomyTreeSHA256 != treeHash || a.Recipe.TaxonomyHash != treeHash || a.FamiliesHash != familiesHash || a.Recipe.Article.FamiliesHash != familiesHash {
		return a, fmt.Errorf("articles artifact recipe, tree identity or families mismatch")
	}
	legacyShape := ArticleArtifact{Recipe: a.Recipe, Articles: a.Articles}
	if err := validateArticleRecords(legacyShape); err != nil {
		return a, err
	}
	return a, nil
}

func ReadArticleArtifactV2ForScore(path, treeHash, familiesHash string) (ArticleArtifactV2, error) {
	return ReadArticleArtifactV2(path, treeHash, familiesHash)
}

func writeArticles(dir string, s Submission) error {
	a, err := renderArticleArtifact(s)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return fmt.Errorf("encode articles artifact: %w", err)
	}
	b = append(b, '\n')
	if err = writeOnce(filepath.Join(dir, "articles.json"), b); err != nil {
		return err
	}
	return writeOnce(filepath.Join(dir, "MANIFEST.sha256"), []byte(digest(b)+"  articles.json\n"))
}
