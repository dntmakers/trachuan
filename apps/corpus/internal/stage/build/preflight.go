package build

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func (*Stage) PreflightBuildCache(ctx context.Context, env stage.Env, run stage.Run, _ stage.Item) error {
	if _, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run); err != nil {
		return fmt.Errorf("verify predecessor: %w", err)
	}
	return nil
}
