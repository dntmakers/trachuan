package stage

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/store"
)

type replayGapKey struct{ kind, detail string }

func sameItemGaps(ctx context.Context, q *store.Queries, c *Commit) (bool, error) {
	rows, err := q.ListItemGaps(ctx, store.ListItemGapsParams{RunID: c.RunID, Stage: c.Stage, ItemKey: c.ItemKey})
	if err != nil {
		return false, fmt.Errorf("list item gaps: %w", err)
	}
	if len(rows) != len(c.Gaps) {
		return false, nil
	}
	gaps := make(map[replayGapKey]Gap, len(c.Gaps))
	for _, gap := range c.Gaps {
		key := replayGapKey{kind: gap.Kind, detail: gap.Detail}
		if _, exists := gaps[key]; exists {
			return false, nil
		}
		gaps[key] = gap
	}
	for _, row := range rows {
		gap, exists := gaps[replayGapKey{kind: row.Kind, detail: row.Detail}]
		if !exists || !sameString(row.Source, optionalString(gap.Source)) || !sameString(row.Origin, optionalString(string(gap.Origin))) || !sameString(row.Cause, optionalString(string(gap.Cause))) || !sameString(row.Endpoint, optionalString(gap.Endpoint)) || !sameString(row.EvidenceRef, optionalString(gap.EvidenceRef)) || row.HttpStatus.Valid != (gap.HTTPStatus != nil) || (row.HttpStatus.Valid && row.HttpStatus.Int32 != *gap.HTTPStatus) {
			return false, nil
		}
	}
	return true, nil
}
