package retrieval

import (
	"context"
	"errors"
	"fmt"
)

func (e *Engine) Search(ctx context.Context, req Request) (Response, error) {
	e.countSearch()
	recipe := e.release.RetrievalRecipe
	if recipe.Abstention.Threshold == nil {
		return Response{}, errors.New("uncalibrated retrieval recipe")
	}
	req, c, err := e.searchRequest(req)
	if err != nil {
		return Response{}, err
	}
	prepared, err := e.Prepare(ctx, req)
	if err != nil {
		return Response{}, fmt.Errorf("prepare search: %w", err)
	}
	var pending candidatePublication
	cache := e.candidateCache(ctx)
	if cache != nil {
		pending.CandidateCache = cache
		cache = &pending
	}
	arms, err := e.collectWithCandidates(ctx, prepared, Depths{Dense: recipe.DenseDepth, Lexical: recipe.LexicalDepth}, false, nil, cache)
	if err != nil {
		return Response{}, fmt.Errorf("collect search: %w", err)
	}
	walk, err := buildSearchWalk(arms, recipe, c.FirstLimit, req.Arms)
	if err != nil {
		return Response{}, fmt.Errorf("plan search: %w", err)
	}
	var docs map[string]DocumentEntry
	if len(req.DocTypes)+len(req.Issuers) > 0 || req.IssuedFrom != nil || req.IssuedTo != nil {
		var keys []string
		for _, gs := range [][]Group{walk.primary, walk.nonCurrent} {
			for _, g := range gs {
				keys = append(keys, g.Identity.DocumentKey)
			}
		}
		docs, err = e.filterDocuments(ctx, keys)
		if err != nil {
			return Response{}, fmt.Errorf("load filter documents: %w", err)
		}
	}
	if err = walk.filter(req, arms.EffectiveNodes, arms.NodeAncestors, docs); err != nil {
		return Response{}, fmt.Errorf("filter search: %w", err)
	}
	response, err := walk.page(arms, recipe, req, c)
	if err != nil {
		return Response{}, fmt.Errorf("shape search: %w", err)
	}
	if prepared.QueryChanged {
		response.RestoredQuery = prepared.EffectiveQuery
	}
	if err := e.LoadDecisions(ctx, response.Hits, response.NonCurrent); err != nil {
		return Response{}, fmt.Errorf("load validity decisions: %w", err)
	}
	for _, hits := range [][]Hit{response.Hits, response.NonCurrent} {
		for i := range hits {
			hits[i].Number = presentMetadata(hits[i].Number)
			hits[i].Title = presentMetadata(hits[i].Title)
			hits[i].Relations = presentRelations(hits[i].Relations)
			hits[i].Warnings = presentWarnings(hits[i].Warnings)
		}
	}
	pending.publish(ctx)
	return response, nil
}
