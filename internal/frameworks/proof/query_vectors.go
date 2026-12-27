//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"reflect"
	"sync"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
)

var ErrProofRuntime error = codedSentinel{message: "runtime", code: CodeRuntime}

type proofRuntimeError struct{ cause error }

func (e proofRuntimeError) Error() string   { return "runtime" }
func (e proofRuntimeError) Unwrap() []error { return []error{ErrProofRuntime, e.cause} }

func runtimeFailure(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return errors.Join(ctxErr, err)
	}
	return proofRuntimeError{cause: StepFailure(CodeRuntime, err)}
}

type checkedQuerySource struct {
	source retrieval.Embedder
	recipe embedding.Recipe
}

func (s checkedQuerySource) Recipe(context.Context) (embedding.Recipe, error) { return s.recipe, nil }
func (s checkedQuerySource) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	r, err := s.source.Recipe(ctx)
	if err != nil || ctx.Err() != nil {
		return embedding.Vector{}, runtimeFailure(ctx, err)
	}
	if r != s.recipe {
		return embedding.Vector{}, ErrProofRuntime
	}
	v, err := s.source.Embed(ctx, text)
	if err != nil || ctx.Err() != nil {
		return embedding.Vector{}, runtimeFailure(ctx, err)
	}
	if err := serve.ValidateProofVector(v, s.recipe); err != nil {
		return embedding.Vector{}, runtimeFailure(ctx, err)
	}
	return v, nil
}

type queryFlight struct {
	cache *evaluate.QueryCache
	done  chan struct{}
	state uint8
}

func (f *queryFlight) finish(published bool) bool {
	if f.state != 0 {
		return false
	}
	f.state = 1
	if !published {
		f.state = 2
	}
	close(f.done)
	return true
}

type PinnedQueryCache struct {
	source  checkedQuerySource
	mu      sync.Mutex
	queries map[string]*queryFlight
}

func NewPinnedQueryCache(ctx context.Context, denseJSON []byte, source retrieval.Embedder) (*PinnedQueryCache, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dense, err := build.DecodeProofPair(denseJSON, build.ServicePair)
	if err != nil {
		return nil, err
	}
	if source == nil {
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
	if err != nil || ctx.Err() != nil {
		return nil, runtimeFailure(ctx, err)
	}
	if recipe != dense.Query {
		return nil, ErrProofRuntime
	}
	return &PinnedQueryCache{source: checkedQuerySource{source: source, recipe: recipe}, queries: map[string]*queryFlight{}}, nil
}
func (*PinnedQueryCache) ProofQueryCache() {}

func (c *PinnedQueryCache) Recipe(ctx context.Context) (embedding.Recipe, error) {
	if err := ctx.Err(); err != nil {
		return embedding.Recipe{}, err
	}
	return c.source.recipe, nil
}
func (c *PinnedQueryCache) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	for {
		if err := ctx.Err(); err != nil {
			return embedding.Vector{}, err
		}
		c.mu.Lock()
		flight, ok := c.queries[text]
		if !ok {
			flight = &queryFlight{cache: evaluate.NewQueryCache(c.source), done: make(chan struct{})}
			c.queries[text] = flight
		}
		c.mu.Unlock()
		if !ok {
			go func() {
				_, _ = flight.cache.Embed(ctx, text)
				c.mu.Lock()
				if c.queries[text] == flight {
					published := ctx.Err() == nil
					if flight.finish(published) && !published {
						delete(c.queries, text)
					}
				}
				c.mu.Unlock()
			}()
		}
		select {
		case <-ctx.Done():
			if !ok {
				c.mu.Lock()
				if c.queries[text] == flight && flight.finish(false) {
					delete(c.queries, text)
				}
				c.mu.Unlock()
			}
			return embedding.Vector{}, ctx.Err()
		case <-flight.done:
		}
		c.mu.Lock()
		current := c.queries[text] == flight
		c.mu.Unlock()
		if current {
			vector, err := flight.cache.Embed(ctx, text)
			if err == nil {
				observeVector(ctx, text, vector, c.source.recipe)
			}
			return vector, err
		}
	}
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
			return runtimeFailure(ctx, err)
		}
	}
	return nil
}
