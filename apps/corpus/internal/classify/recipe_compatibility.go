package classify

import (
	"encoding/hex"
	"fmt"
)

func projectRecipe1(document, article Recipe, treeHash string) (Recipe, Recipe, error) {
	tree, err := hex.DecodeString(treeHash)
	if err != nil || len(tree) != 32 || document.Version != 1 || document.Article != nil || article.Version != 1 || article.Article == nil {
		return Recipe{}, Recipe{}, fmt.Errorf("invalid recipe compatibility input")
	}
	if err = document.validate(true); err != nil {
		return Recipe{}, Recipe{}, fmt.Errorf("invalid original document recipe: %w", err)
	}
	articleBase := article.documentRecipe()
	if document.Provider == "" && articleBase.Provider == "anthropic" {
		articleBase.Provider = ""
	}
	if err = article.validate(true); err != nil || articleBase.Hash() != document.Hash() || article.Article.SourceRecipeHash != document.Hash() {
		return Recipe{}, Recipe{}, fmt.Errorf("invalid original article recipe source")
	}
	document.Version = 2
	document.TaxonomyHash = treeHash
	article.Version = 2
	article.TaxonomyHash = treeHash
	article.Article = &ArticleRecipe{
		SourceRecipeHash: document.Hash(),
		FamiliesHash:     article.Article.FamiliesHash,
		PromptVersion:    article.Article.PromptVersion,
		SchemaVersion:    article.Article.SchemaVersion,
		MaxTokens:        article.Article.MaxTokens,
		Step:             article.Article.Step,
		Step1Hash:        article.Article.Step1Hash,
	}
	return document, article, nil
}
