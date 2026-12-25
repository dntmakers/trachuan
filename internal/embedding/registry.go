package embedding

import (
	"embed"
	"fmt"
	"io/fs"
	"sync"
)

//go:embed all:recipes
var recipeFiles embed.FS

var embeddedRegistry = sync.OnceValues(func() (*Registry, error) {
	directory, err := fs.Sub(recipeFiles, "recipes")
	if err != nil {
		return nil, fmt.Errorf("open embedded recipes: %w", err)
	}
	return LoadRegistry(directory)
})

type PairHashes struct {
	Document string
	Query    string
}

type Pair struct {
	ID       string
	Document Recipe
	Query    Recipe
	hashes   PairHashes
}

func (p Pair) Hashes() PairHashes { return p.hashes }

type Registry struct {
	revision int64
	service  Pair
	writer   Pair
	pairs    map[PairHashes]Pair
	classes  map[string]string
}

func EmbeddedRegistry() (*Registry, error) { return embeddedRegistry() }

func (r *Registry) Revision() int64 { return r.revision }

func (r *Registry) Service() Pair { return r.service }

func (r *Registry) Writer() Pair { return r.writer }

func (r *Registry) Lookup(hashes PairHashes) (Pair, bool) {
	pair, ok := r.pairs[hashes]
	return pair, ok
}

func (r *Registry) ServiceAccepts(stored PairHashes) bool {
	return r.equivalent(stored, r.service.hashes)
}

func (r *Registry) SameRecipeForMRR(first, second PairHashes) bool {
	return r.equivalent(first, second)
}

func (r *Registry) equivalent(first, second PairHashes) bool {
	firstPair, firstOK := r.Lookup(first)
	secondPair, secondOK := r.Lookup(second)
	if !firstOK || !secondOK {
		return false
	}
	if first == second {
		return true
	}
	firstClass, firstOK := r.classes[firstPair.ID]
	secondClass, secondOK := r.classes[secondPair.ID]
	return firstOK && secondOK && firstClass == secondClass
}
