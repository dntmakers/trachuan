package extract

import (
	"context"
	"errors"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

type componentAuthority = membership.ComponentAuthority

func componentRunAuthority(ctx context.Context, q *store.Queries, run stage.Run) (componentAuthority, error) {
	authority, err := membership.ReadComponentAuthority(ctx, q, run.ID, run.Snapshot.SourceList, run.Snapshot.Stages, run.Snapshot.Recipes["fetch"])
	var pending *membership.PendingFetchError
	if errors.As(err, &pending) {
		return componentAuthority{}, stage.Retryable(err)
	}
	return authority, err
}
