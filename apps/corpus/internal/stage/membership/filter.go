package membership

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func FinalActiveKeys(ctx context.Context, q *store.Queries, runID int64, sourceList []byte) (map[string]bool, error) {
	list, err := source.Parse(sourceList)
	if err != nil {
		return nil, fmt.Errorf("parse source list: %w", err)
	}
	if list.VBPL.SelectionVersion == 0 {
		return nil, nil
	}
	phase, err := ReadPhase(ctx, q, runID, Final)
	if err != nil {
		return nil, fmt.Errorf("read final membership: %w", err)
	}
	keys := make(map[string]bool, len(phase.Active))
	for _, entry := range phase.Active {
		keys[entry.DocumentKey] = true
	}
	return keys, nil
}
