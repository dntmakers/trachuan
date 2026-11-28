package cli

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/output"
)

type frameworksChildKey struct{}

type frameworksChild struct {
	gate  *output.Gate
	close func()
}

func WithFrameworksChild(ctx context.Context, gate *output.Gate, closeChild func()) context.Context {
	return context.WithValue(ctx, frameworksChildKey{}, frameworksChild{gate: gate, close: closeChild})
}
