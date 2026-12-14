package admission

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
)

var ErrWriteDeadline = errors.New("write deadline refused")
var ErrPermissionRevoked = errors.New("permission revoked before write")

type startKey struct{}

type startToken struct {
	gate       *Gate
	ctx        context.Context
	permission func(context.Context) error
	reserve    func(context.Context, time.Time) error
	started    bool
	writeTried bool
	writeDone  chan struct{}
	tried      bool
	finished   bool
	expired    bool
	done       chan struct{}
	err        error
}

func (g *Gate) stop(cause error) {
	g.writeMu.Lock()
	g.cancel(cause)
	writer, done := g.writer, g.writeDone
	g.writeMu.Unlock()
	if writer != nil {
		_ = writer.Close()
	}
	g.startMu.Lock()
	g.cancel(cause)
	g.startMu.Unlock()
	if done != nil {
		<-done
	}
}

func permissionCancellationOnly(err, cause error) bool {
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if !permissionCancellationOnly(child, cause) {
				return false
			}
		}
		return true
	}
	if single, ok := err.(interface{ Unwrap() error }); ok {
		return permissionCancellationOnly(single.Unwrap(), cause)
	}
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(cause, err)
}

func AcquireWrite(ctx context.Context, conn net.Conn) (func(), error) {
	if ctx == nil || conn == nil {
		return nil, errors.New("write requires context and connection")
	}
	token, ok := ctx.Value(startKey{}).(*startToken)
	if !ok || token == nil {
		return nil, errors.New("context is not an admission")
	}
	g := token.gate
	select {
	case g.writeQueue <- struct{}{}:
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	case <-g.ctx.Done():
		return nil, context.Cause(g.ctx)
	}
	acquired := false
	defer func() {
		if !acquired {
			<-g.writeQueue
		}
	}()
	for {
		g.startMu.Lock()
		if token.expired || !token.started || token.writeTried {
			g.startMu.Unlock()
			return nil, errors.New("write admission is not live")
		}
		if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
			g.startMu.Unlock()
			return nil, cause
		}
		g.mu.Lock()
		now := time.Now()
		end, err := g.check(now)
		g.mu.Unlock()
		g.writeMu.Lock()
		wait := g.writeNext.Sub(now)
		g.writeMu.Unlock()
		g.startMu.Unlock()
		if err != nil {
			return nil, err
		}
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return nil, context.Cause(ctx)
			case <-g.ctx.Done():
				timer.Stop()
				return nil, context.Cause(g.ctx)
			}
			continue
		}
		if deadline, ok := ctx.Deadline(); ok && deadline.Before(end) {
			end = deadline
		}
		if deadlineErr := conn.SetWriteDeadline(end); deadlineErr != nil {
			return nil, errors.Join(ErrWriteDeadline, deadlineErr)
		}
		if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
			return nil, cause
		}
		permissionCtx, cancelPermission := context.WithCancelCause(ctx)
		stopAttempt := context.AfterFunc(token.ctx, func() { cancelPermission(context.Cause(token.ctx)) })
		stopGate := context.AfterFunc(g.ctx, func() { cancelPermission(context.Cause(g.ctx)) })
		permissionErr := token.permission(permissionCtx)
		stopAttempt()
		stopGate()
		cancelPermission(nil)
		if permissionErr != nil {
			cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx))
			if cause != nil && permissionCancellationOnly(permissionErr, cause) {
				return nil, errors.Join(permissionErr, cause)
			}
			return nil, errors.Join(ErrPermissionRevoked, permissionErr, cause)
		}
		g.startMu.Lock()
		if token.expired || !token.started || token.writeTried {
			g.startMu.Unlock()
			return nil, errors.New("write admission is not live")
		}
		g.writeMu.Lock()
		if cause := errors.Join(context.Cause(ctx), context.Cause(token.ctx), context.Cause(g.ctx)); cause != nil {
			g.writeMu.Unlock()
			g.startMu.Unlock()
			return nil, cause
		}
		g.mu.Lock()
		_, err = g.check(time.Now())
		g.mu.Unlock()
		if err != nil {
			g.writeMu.Unlock()
			g.startMu.Unlock()
			return nil, err
		}
		token.writeTried = true
		g.writer = conn
		g.writeDone = make(chan struct{})
		done := g.writeDone
		token.writeDone = done
		g.writeMu.Unlock()
		g.startMu.Unlock()
		acquired = true
		return func() {
			g.writeMu.Lock()
			g.writeNext = time.Now().Add(g.interval)
			g.writer = nil
			g.writeDone = nil
			close(done)
			g.writeMu.Unlock()
			<-g.writeQueue
		}, nil
	}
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
