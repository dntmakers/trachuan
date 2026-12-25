package embedding

import (
	"embed"
	"fmt"
	"io/fs"
	"sync"
)

//go:embed recipes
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

func (r *Registry) Compatible(stored, live PairHashes) bool {
	storedPair, storedOK := r.Lookup(stored)
	livePair, liveOK := r.Lookup(live)
	if !storedOK || !liveOK {
		return false
	}
	if stored == live {
		return true
	}
	storedClass, storedOK := r.classes[storedPair.ID]
	liveClass, liveOK := r.classes[livePair.ID]
	return storedOK && liveOK && storedClass == liveClass
}
