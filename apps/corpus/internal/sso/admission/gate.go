package admission

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

var ErrPaused = errors.New("admission paused")
var ErrClock = errors.New("untrusted clock")
var ErrAttemptTimeout = errors.New("attempt timeout")

type RetryAfter struct {
	Value      string
	ReceivedAt time.Time
}

type Outcome struct {
	Status     int
	Challenge  bool
	RetryAfter []RetryAfter
}

type Gate struct {
	mu           sync.Mutex
	startMu      sync.Mutex
	writeMu      sync.Mutex
	queue        chan struct{}
	writeQueue   chan struct{}
	writeNext    time.Time
	writer       net.Conn
	writeDone    chan struct{}
	slots        chan struct{}
	interval     time.Duration
	next         time.Time
	base         time.Time
	last         time.Time
	location     *time.Location
	hasMonotonic func(time.Time) bool
	ctx          context.Context
	cancel       context.CancelCauseFunc
}

func newGate(rps, concurrency int) (*Gate, error) {
	if rps < 1 || rps > 16 || concurrency < 1 || concurrency > 16 {
		return nil, errors.New("rate and concurrency must be within 1..16")
	}
	location, err := time.LoadLocation("Asia/Singapore")
	if err != nil {
		return nil, fmt.Errorf("load Singapore time: %w", err)
	}
	now := time.Now()
	ctx, cancel := context.WithCancelCause(context.Background())
	return &Gate{queue: make(chan struct{}, 1), writeQueue: make(chan struct{}, 1), slots: make(chan struct{}, concurrency), interval: (time.Second + time.Duration(rps) - 1) / time.Duration(rps), base: now, last: now, location: location, hasMonotonic: func(t time.Time) bool { return t != t.Round(0) }, ctx: ctx, cancel: cancel}, nil
}

func (g *Gate) check(now time.Time) (time.Time, error) {
	if !g.hasMonotonic(now) || !g.hasMonotonic(g.base) || now.Before(g.base) || now.Round(0).Before(g.last.Round(0)) {
		g.cancel(ErrClock)
		return time.Time{}, ErrClock
	}
	wall := now.Round(0).Sub(g.base.Round(0))
	mono := now.Sub(g.base)
	if wall-mono > time.Second || mono-wall > time.Second {
		g.cancel(ErrClock)
		return time.Time{}, ErrClock
	}
	g.last = now
	local := now.In(g.location)
	start := time.Date(local.Year(), local.Month(), local.Day(), 3, 0, 1, 0, g.location)
	end := time.Date(local.Year(), local.Month(), local.Day(), 6, 59, 59, 0, g.location)
	if local.Before(start) || !local.Before(end) {
		return time.Time{}, ErrWindowClosed
	}
	return end, nil
}

func (g *Gate) Do(ctx context.Context, permission func(context.Context) error, reserve func(context.Context, time.Time) error, transfer func(context.Context) (Outcome, error)) error {
	if cause := context.Cause(g.ctx); cause != nil {
		return cause
	}
	if permission == nil || reserve == nil || transfer == nil {
		return errors.New("permission, reservation and transfer are required")
	}
	g.mu.Lock()
	end, err := g.check(time.Now())
	g.mu.Unlock()
	if err != nil {
		return err
	}
	window, stopWindow := context.WithDeadlineCause(ctx, end, ErrWindowClosed)
	defer stopWindow()
	attempt, cancel := context.WithCancelCause(window)
	defer cancel(nil)
	stop := context.AfterFunc(g.ctx, func() { cancel(context.Cause(g.ctx)) })
	defer stop()
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	case <-attempt.Done():
		return context.Cause(attempt)
	}
	transferCtx, stopTransfer := context.WithTimeoutCause(attempt, 30*time.Second, ErrAttemptTimeout)
	defer stopTransfer()
	if cause := errors.Join(context.Cause(transferCtx), context.Cause(g.ctx)); cause != nil {
		return cause
	}
	token := &startToken{gate: g, ctx: transferCtx, permission: permission, reserve: reserve, done: make(chan struct{})}
	transferCtx = context.WithValue(transferCtx, startKey{}, token)
	outcome, err := transfer(transferCtx)
	g.startMu.Lock()
	token.expired = true
	pending := token.tried && !token.finished
	writeDone := token.writeDone
	g.startMu.Unlock()
	if pending {
		stopTransfer()
		<-token.done
	}
	if writeDone != nil {
		select {
		case <-writeDone:
		default:
			stopTransfer()
			<-writeDone
		}
	}
	g.startMu.Lock()
	started, startErr := token.started, token.err
	g.startMu.Unlock()
	if err == nil && !started {
		err = errors.New("transfer returned without starting")
	}
	err = errors.Join(err, startErr)
	if outcome.Status == 401 || outcome.Status == 403 || outcome.Status == 429 || outcome.Challenge || len(outcome.RetryAfter) > 0 {
		g.stop(ErrPaused)
		return errors.Join(ErrPaused, err)
	}
	if cause := errors.Join(context.Cause(transferCtx), context.Cause(g.ctx)); cause != nil {
		return errors.Join(cause, err)
	}
	return err
}
