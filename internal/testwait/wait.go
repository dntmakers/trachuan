package testwait

import (
	"context"
	"time"
)

type Test interface {
	Helper()
	Cleanup(func())
	Deadline() (time.Time, bool)
}

func Context(t Test, parent context.Context) context.Context {
	t.Helper()
	var ctx context.Context
	var cancel context.CancelFunc
	if deadline, ok := t.Deadline(); ok {
		margin := min(5*time.Second, max(0, time.Until(deadline)/10))
		ctx, cancel = context.WithDeadline(parent, deadline.Add(-margin))
	} else {
		ctx, cancel = context.WithTimeout(parent, 2*time.Minute)
	}
	t.Cleanup(cancel)
	return ctx
}
