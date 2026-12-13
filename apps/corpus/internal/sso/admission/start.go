package admission

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type startKey struct{}

type startToken struct {
	gate       *Gate
	ctx        context.Context
	permission func(context.Context) error
	reserve    func(context.Context, time.Time) error
	started    bool
	tried      bool
	finished   bool
	expired    bool
	done       chan struct{}
	err        error
}

func (g *Gate) stop(cause error) {
	g.cancel(cause)
	g.startMu.Lock()
	g.cancel(cause)
	g.startMu.Unlock()
}

func Start(ctx context.Context, initiate func() error) (result error) {
	if ctx == nil {
		return errors.New("start requires context and initiation")
	}
	token, ok := ctx.Value(startKey{}).(*startToken)
	if !ok || token == nil {
		return errors.New("context is not an admission")
	}
	g := token.gate
	g.startMu.Lock()
	if token.expired || token.tried {
		g.startMu.Unlock()
		return errors.New("admission already used or expired")
	}
	token.tried = true
	g.startMu.Unlock()
	defer func() {
		g.startMu.Lock()
		token.err = result
		token.finished = true
		close(token.done)
		g.startMu.Unlock()
	}()
	if initiate == nil {
		return errors.New("start requires initiation")
	}
	callCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stopAttempt := context.AfterFunc(token.ctx, func() { cancel(context.Cause(token.ctx)) })
	defer stopAttempt()
	stopGate := context.AfterFunc(g.ctx, func() { cancel(context.Cause(g.ctx)) })
	defer stopGate()
	select {
	case g.queue <- struct{}{}:
		defer func() { <-g.queue }()
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-token.ctx.Done():
		return context.Cause(token.ctx)
	case <-g.ctx.Done():
		return context.Cause(g.ctx)
	}
	for {
		g.startMu.Lock()
		if token.expired || token.started {
			g.startMu.Unlock()
			return errors.New("admission already used or expired")
		}
		if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
			g.startMu.Unlock()
			return cause
		}
		g.mu.Lock()
		now := time.Now()
		_, err := g.check(now)
		g.mu.Unlock()
		if err != nil {
			g.startMu.Unlock()
			return err
		}
		wait := g.next.Sub(now)
		g.startMu.Unlock()
		if wait <= 0 {
			break
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return context.Cause(ctx)
		case <-token.ctx.Done():
			timer.Stop()
			return context.Cause(token.ctx)
		case <-g.ctx.Done():
			timer.Stop()
			return context.Cause(g.ctx)
		}
	}
	if err := token.permission(callCtx); err != nil {
		return fmt.Errorf("permission: %w", errors.Join(err, context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)))
	}
	if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
		return cause
	}
	g.mu.Lock()
	reserveAt := time.Now()
	_, clockErr := g.check(reserveAt)
	g.mu.Unlock()
	if clockErr != nil {
		return clockErr
	}
	if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
		return cause
	}
	if err := token.reserve(callCtx, reserveAt); err != nil {
		return fmt.Errorf("reserve: %w", errors.Join(err, context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)))
	}
	g.startMu.Lock()
	defer g.startMu.Unlock()
	if token.expired || token.started {
		return errors.New("admission already used or expired")
	}
	if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
		return cause
	}
	g.mu.Lock()
	now := time.Now()
	_, err := g.check(now)
	g.mu.Unlock()
	if err != nil {
		return err
	}
	if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
		return cause
	}
	token.started = true
	g.next = now.Add(g.interval)
	return initiate()
}
