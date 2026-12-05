package classify

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"danny.vn/trachuan/apps/corpus/internal/openaibatch"
)

func RunOpenAIArticleTrial(ctx context.Context, o OpenAITrialOptions, client *OpenAITrialClient, articles []Article, families FamilyArtifact, nodes []Node) (OpenAITrialSummary, error) {
	if o.Recipe.Article == nil || o.Recipe.Article.SourceRecipeHash != families.RecipeHash || families.RecipeHash != families.Recipe.Hash() || families.TaxonomyHash != o.Recipe.TaxonomyHash {
		return OpenAITrialSummary{}, fmt.Errorf("article trial recipe and families artifact differ")
	}
	if err := ValidateArticleFamilies(articles, families); err != nil {
		return OpenAITrialSummary{}, err
	}
	return runOpenAITrial(ctx, "article", o, client, func(t *openAITrial) error {
		return t.planArticles(ctx, articles, families, nodes)
	})
}

func (t *openAITrial) planArticles(ctx context.Context, articles []Article, families FamilyArtifact, nodes []Node) error {
	r := t.o.Recipe
	var groups [][]Article
	seen := map[string]bool{}
	for start := 0; start < len(articles); {
		a := articles[start]
		end := start + 1
		for end < len(articles) && articles[end].DocumentKey == a.DocumentKey && articles[end].Chapter == a.Chapter && (r.Article.Step == 2 || a.Chapter != "" || end-start < 12) {
			end++
		}
		for _, article := range articles[start:end] {
			key := article.DocumentKey + "/" + article.Anchor
			if article.DocumentKey == "" || article.Anchor == "" || seen[key] {
				return fmt.Errorf("empty or duplicate selected article")
			}
			seen[key] = true
		}
		groups = append(groups, articles[start:end])
		start = end
	}
	if len(groups) == 0 {
		return fmt.Errorf("article recipe and selected articles are required")
	}
	plans := make([]ArticlePlan, len(groups))
	bodiesByGroup := make([]map[[2]string][]byte, len(groups))
	err := parallelTrialCounts(ctx, len(groups), func(ctx context.Context, i int) error {
		bodies := map[[2]string][]byte{}
		plan, err := buildArticlePlan(ctx, r, groups[i], families.Documents, nodes, func(ctx context.Context, req ArticleRequest) (int64, error) {
			body, countBody, err := BuildOpenAIArticleRequest(r, req)
			if errors.Is(err, ErrOpenAISchemaLimit) {
				return r.InputBound + 1, nil
			}
			if err != nil {
				return 0, err
			}
			n, err := t.count(ctx, body, countBody)
			if err == nil && n <= r.InputBound {
				bodies[[2]string{req.DocumentKey, req.Articles[0].Anchor}] = body
			}
			return n, err
		})
		plans[i], bodiesByGroup[i] = plan, bodies
		return err
	})
	if err != nil {
		return err
	}
	var plan ArticlePlan
	bodies := map[[2]string][]byte{}
	for i, groupPlan := range plans {
		plan.Requests = append(plan.Requests, groupPlan.Requests...)
		plan.Skipped = append(plan.Skipped, groupPlan.Skipped...)
		for key, body := range bodiesByGroup[i] {
			bodies[key] = body
		}
	}
	t.nodes = nodes
	meta := &ArticleMetadata{LabelsHash: t.o.LabelsHash, Skipped: plan.Skipped}
	for i, req := range plan.Requests {
		body := bodies[[2]string{req.DocumentKey, req.Articles[0].Anchor}]
		if len(body) == 0 || t.counts[openAICountKey(body)] != req.InputTokens {
			return fmt.Errorf("article trial plan has no matching counted request")
		}
		item := Item{Key: strconv.Itoa(i), RequestHash: openAICountKey(body), InputTokens: req.InputTokens, Article: &req}
		if i == 0 {
			item.ArticleMeta = meta
		}
		t.result.Items = append(t.result.Items, item)
		t.parts = append(t.parts, openAITrialItem{openaibatch.Item{ID: strconv.Itoa(i), Body: body}, i, req.InputTokens})
	}
	if len(t.parts) == 0 {
		t.result.Items = []Item{{ArticleMeta: meta, Local: true}}
	}
	return nil
}
