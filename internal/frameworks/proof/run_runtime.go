//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"errors"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/retrieval"
)

type RunServices struct {
	queries   *PinnedQueryCache
	documents build.Embedder
	proof     string
}

func OpenRunServices(ctx context.Context, f *Frozen, source retrieval.Embedder, documents build.Embedder) (*RunServices, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f == nil || documents == nil {
		return nil, fail(CodeInternal, errors.New("run services need a freeze and a document embedder"))
	}
	if !bytes.Equal(f.Runtime.Predecessor, f.Runtime.Current) || !bytes.Equal(f.Runtime.Recorded["two"], f.Runtime.Current) || !bytes.Equal(f.Runtime.Recorded["eight"], f.Runtime.Current) {
		return nil, fail(CodeRuntime, errors.New("frozen dense recipes differ"))
	}
	cases, err := f.allCases()
	if err != nil {
		return nil, err
	}
	queries, err := NewPinnedQueryCache(ctx, f.Runtime.Current, source)
	if err != nil {
		return nil, err
	}
	writer, err := build.ProofWriterPair()
	if err != nil {
		return nil, err
	}
	if documents.Recipe() != embedding.StageRecipeHash(writer.Document) {
		return nil, fail(CodeRuntime, errors.New("document embedder recipe differs"))
	}
	if err = documents.Check(ctx); err != nil {
		return nil, runtimeFailure(ctx, err)
	}
	if err = queries.PrepareRequired(ctx, cases); err != nil {
		return nil, err
	}
	return &RunServices{queries: queries, documents: documents, proof: f.ID}, nil
}

func (s *RunServices) Queries() *PinnedQueryCache { return s.queries }

func (f *Frozen) allCases() ([]evaluate.GoldenCase, error) {
	var cases []evaluate.GoldenCase
	for _, rel := range f.ReferencedReleases() {
		evidence, ok := f.Evidence[rel]
		if !ok {
			return nil, fail(CodeInternal, errors.New("frozen cases unavailable"))
		}
		cases = append(cases, evidence.Cases...)
	}
	return cases, nil
}
