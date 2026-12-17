//go:build !frameworksproof

package cli

import (
	"context"
	"io"
)

func runFrameworkProof(_ context.Context, _ []string, _, _ io.Writer) int {
	return 2
}
