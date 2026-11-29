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
	childCtx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-gate.ParentDone():
			cancel()
		case <-childCtx.Done():
		}
	}()
	cleanup := func() {
		cancel()
		closeChild()
	}
	return context.WithValue(childCtx, frameworksChildKey{}, frameworksChild{gate: gate, close: cleanup})
}
