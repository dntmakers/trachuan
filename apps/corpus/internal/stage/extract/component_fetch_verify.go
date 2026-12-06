package extract

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

func verifiedComponentFetchMembers(ctx context.Context, dir, expected, contract string) (map[string]string, error) {
	if contract != stage.ExtractRecordComponentsV2 {
		return verifiedFetchMembers(dir, expected)
	}
	members, err := artifact.VerifyFetchBounded(ctx, dir, expected, fetch.ComponentFetchManifestLimit)
	if err != nil {
		return nil, stage.Retryable(fmt.Errorf("verify fetch artifact: %w", err))
	}
	return members, nil
}
