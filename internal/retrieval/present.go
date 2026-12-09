package retrieval

import (
	"context"
	"fmt"
)

// DefaultLimit returns the search limit for the requested detail.
func DefaultLimit(d Detail) int {
	if d == DetailFull {
		return FullDefaultLimit
	}
	return CompactDefaultLimit
}

// Present loads document metadata and presents search evidence.
func (e *Engine) Present(ctx context.Context, resp Response, d Detail) (SearchResult, error) {
	seen := make(map[string]bool)
	var keys []string
	for _, hits := range [][]Hit{resp.Hits, resp.NonCurrent} {
		for _, h := range hits {
			if !seen[h.Identity.DocumentKey] {
				seen[h.Identity.DocumentKey] = true
				keys = append(keys, h.Identity.DocumentKey)
			}
		}
	}
	docs, err := e.Documents(ctx, keys)
	if err != nil {
		return SearchResult{}, fmt.Errorf("load presentation documents: %w", err)
	}
	refs, err := e.nodeIndex(ctx, documentNodeCodes(docs))
	if err != nil {
		return SearchResult{}, fmt.Errorf("load presentation nodes: %w", err)
	}
	result := present(resp, docs, d)
	for code, ref := range refs {
		result.Nodes[code] = ref
	}
	return result, nil
}

func present(resp Response, docs map[string]DocumentEntry, d Detail) SearchResult {
	result := SearchResult{OutsideFilterCount: resp.OutsideFilterCount, NextCursor: resp.NextCursor, Nodes: map[string]NodeRef{}, Release: resp.Release, Abstain: resp.Abstain, Reason: resp.Reason, Message: resp.Message, RestoredQuery: resp.RestoredQuery, Gaps: resp.Gaps, Documents: make(map[string]DocumentEntry)}
	for code, ref := range resp.Nodes {
		result.Nodes[code] = ref
	}
	seen := make(map[string]bool)
	convert := func(hits []Hit) []PresentedHit {
		var presented []PresentedHit
		for _, h := range hits {
			key := h.Identity.DocumentKey
			if !seen[key] {
				seen[key] = true
				if doc, ok := docs[key]; ok {
					doc = presentDocument(doc)
					if doc.Nodes == nil {
						doc.Nodes = []string{}
					}
					doc.Status = Status{Class: h.Stamp.StatusClass, Basis: h.Stamp.Basis, StatusBasis: h.Stamp.StatusBasis, Current: h.Stamp.Current}
					result.Documents[key] = doc
				}
			}
			p := PresentedHit{InFilter: h.InFilter, Nodes: append([]string{}, h.Nodes...), Handle: Handle(h.Identity), Doc: key, Citation: h.Citation, Gaps: h.Gaps, Locator: h.Locator, Warnings: presentWarnings(h.Warnings), WarningsOmitted: h.WarningsOmitted}
			for _, node := range h.Path {
				p.Path = append(p.Path, PresentedPathNode{Label: node.Label, Heading: node.Heading, Anchor: node.Identity.Anchor})
			}
			if d == DetailFull {
				p.Text, p.Fragments, p.Relations, p.Complete = h.Text, h.Fragments, presentRelations(h.Relations), h.Complete
				score := h.Score
				p.Score = &score
				if !h.Complete {
					p.Next = encodeNext(cursor{V: readTokenVersion, Release: resp.Release, Item: ReadItem{Handle: p.Handle}})
				}
			} else {
				p.Snippet, p.Complete = Snippet(h, SnippetCap)
			}
			presented = append(presented, p)
		}
		return presented
	}
	result.Hits = convert(resp.Hits)
	result.NonCurrent = convert(resp.NonCurrent)
	return result
}
