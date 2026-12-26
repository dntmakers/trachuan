package serve

import (
	"encoding/json"

	"danny.vn/trachuan/internal/retrieval"
)

const (
	OutlineBytesMax = 2_000_000
	servedTitleMax  = 3_000
)

func (e *Engine) boundNavigation() error {
	metadata := e.metadata(e.project(Caller{}), Caller{AccessUnavailable: true})
	empty, err := json.Marshal(OutlineResponse{Metadata: metadata})
	if err != nil {
		return ErrUnavailable
	}
	for _, v := range e.versions {
		size := len(empty) + len(`,"entries":[]`) - len(`,`)
		for _, c := range e.partitions[v.id].ordered {
			entry, entryErr := json.Marshal(c.outlineEntry())
			size += len(`,`) + len(entry)
			if entryErr != nil || size > OutlineBytesMax || serializedSize(c.title)-len(`""`) > servedTitleMax {
				return ErrUnavailable
			}
			if serializedSize(ReadUnit{Kind: "head", Head: e.controlHead(v, c, true)}) > retrieval.PartSize {
				return ErrUnavailable
			}
		}
	}
	return nil
}
