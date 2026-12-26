package serve

import "danny.vn/trachuan/internal/embedding"

type PinnedPair struct {
	registry *embedding.Registry
	pair     embedding.PairHashes
}

func PinService(registry *embedding.Registry) PinnedPair {
	if registry == nil {
		return PinnedPair{}
	}
	return PinnedPair{registry, registry.Service().Hashes()}
}

func PinWriter(registry *embedding.Registry) PinnedPair {
	if registry == nil {
		return PinnedPair{}
	}
	return PinnedPair{registry, registry.Writer().Hashes()}
}

func (p PinnedPair) accepts(stored embedding.PairHashes) bool {
	return p.registry != nil && stored == p.pair
}
