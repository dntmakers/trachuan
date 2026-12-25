//go:build !frameworksproof

package cli

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
)

func runFrameworkProof(_ context.Context, _ []string, _ build.Config, _ error) int {
	return 2
}
