//go:build frameworksproof

package serve

import "context"

func SearchRefused(ctx context.Context, err error) bool {
	return ctx.Err() == nil && err == ErrInvalidRequest
}
