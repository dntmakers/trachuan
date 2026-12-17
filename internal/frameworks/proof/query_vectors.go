//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"reflect"
	"sync"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
)

var ErrProofRuntime = errors.New("runtime")

type checkedQuerySource struct {
	source retrieval.Embedder
	recipe embedding.Recipe
}

func (s checkedQuerySource) Recipe(context.Context) (embedding.Recipe, error) { return s.recipe, nil }
func (s checkedQuerySource) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	r, err := s.source.Recipe(ctx)
	if ctx.Err() != nil {
		return embedding.Vector{}, ctx.Err()
	}
	if err != nil || r != s.recipe {
		return embedding.Vector{}, ErrProofRuntime
	}
	v, err := s.source.Embed(ctx, text)
	if ctx.Err() != nil {
		return embedding.Vector{}, ctx.Err()
	}
	if err != nil {
		return embedding.Vector{}, ErrProofRuntime
	}
	if serve.ValidateProofVector(v, s.recipe) != nil {
		return embedding.Vector{}, ErrProofRuntime
	}
	return v, nil
}

type PinnedQueryCache struct {
	cache    *evaluate.QueryCache
	mu       sync.Mutex
	failures map[string]error
}

func NewPinnedQueryCache(ctx context.Context, denseJSON []byte, source retrieval.Embedder) (*PinnedQueryCache, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dense, err := steprecipe.DecodeDense(denseJSON)
	if err != nil || source == nil {
		return nil, ErrProofRuntime
	}
	v := reflect.ValueOf(source)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return nil, ErrProofRuntime
		}
	}
	recipe, err := source.Recipe(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || recipe != dense.Query {
		return nil, ErrProofRuntime
	}
	return &PinnedQueryCache{cache: evaluate.NewQueryCache(checkedQuerySource{source: source, recipe: recipe}), failures: map[string]error{}}, nil
}
func (c *PinnedQueryCache) Recipe(ctx context.Context) (embedding.Recipe, error) {
	return c.cache.Recipe(ctx)
}
func (c *PinnedQueryCache) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.failures[text]; err != nil {
		return embedding.Vector{}, err
	}
	v, err := c.cache.Embed(ctx, text)
	if err != nil {
		c.failures[text] = err
	}
	return v, err
}
func (c *PinnedQueryCache) PrepareRequired(ctx context.Context, cases []evaluate.GoldenCase) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := c.Recipe(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrProofRuntime
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, item := range cases {
		if _, err := c.Embed(ctx, item.Question); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrProofRuntime
		}
	}
	return nil
}
