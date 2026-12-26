//go:build frameworksproof

package evaluate

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/serve"
)

func ProofSearchOutcome(ctx context.Context, err error) bool {
	return serve.SearchRefused(ctx, err)
}
