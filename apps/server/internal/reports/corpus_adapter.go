package reports

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/server/internal/release"
	"danny.vn/trachuan/internal/retrieval"
)

type ReleaseResolver struct{ Resolver *release.Resolver }

func (r ReleaseResolver) Resolve(ctx context.Context, country, requested string) (Lease, error) {
	lease, err := r.Resolver.Resolve(ctx, country, requested)
	if err != nil {
		return Lease{}, fmt.Errorf("resolve report release: %w", err)
	}
	return Lease{Corpus: EngineCorpus{Engine: lease.Engine}, Release: lease.Release, Done: lease.Done}, nil
}

type EngineCorpus struct{ Engine *retrieval.Engine }

func (c EngineCorpus) NormalizeNumber(value string) string {
	return c.Engine.NormalizeNumber(value)
}

func (c EngineCorpus) Document(ctx context.Context, key string) (Document, bool, error) {
	doc, found, err := c.Engine.LookupDocument(ctx, key)
	return Document{Number: doc.Number}, found, err
}

func (c EngineCorpus) AnchorExists(ctx context.Context, key, anchor string) (bool, error) {
	return c.Engine.AnchorExists(ctx, key, anchor)
}

func (c EngineCorpus) HasNumber(ctx context.Context, number string) (bool, error) {
	return c.Engine.HasNumber(ctx, number)
}

func (c EngineCorpus) HasNumberSegment(ctx context.Context, segment string) (bool, error) {
	return c.Engine.HasNumberSegment(ctx, segment)
}
