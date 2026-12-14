package admission

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestGate_AttemptTimeoutCause(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, gateErr := newGate(16, 1)
		if gateErr != nil {
			t.Fatal(gateErr)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		var cause error
		err := g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			<-ctx.Done()
			cause = context.Cause(ctx)
			return Outcome{}, ctx.Err()
		})
		if !errors.Is(cause, ErrAttemptTimeout) || !errors.Is(err, ErrAttemptTimeout) {
			t.Fatalf("cause %v error %v", cause, err)
		}
	})
}

func TestAcquireWrite_PauseDuringPermissionCheck(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		checks := 0
		entered := make(chan struct{})
		done := make(chan error, 1)
		paused := make(chan struct{})
		permission := func(ctx context.Context) error {
			checks++
			if checks == 1 {
				return nil
			}
			close(entered)
			<-ctx.Done()
			return context.Cause(ctx)
		}
		client, server := net.Pipe()
		defer func() { _ = client.Close(); _ = server.Close() }()
		go func() {
			done <- g.Do(context.Background(), permission, reserve, func(ctx context.Context) (Outcome, error) {
				if err := Start(ctx, func() error { return nil }); err != nil {
					return Outcome{}, err
				}
				release, err := AcquireWrite(ctx, client)
				if release != nil {
					release()
				}
				return Outcome{}, err
			})
		}()
		<-entered
		go func() { g.stop(ErrPaused); close(paused) }()
		<-paused
		if err := <-done; !errors.Is(err, ErrPaused) || errors.Is(err, ErrPermissionRevoked) {
			t.Fatalf("error %v", err)
		}
	})
}

func TestAcquireWrite_RevocationWithCancellation(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, gateErr := newGate(16, 1)
		if gateErr != nil {
			t.Fatal(gateErr)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		checks := 0
		denied := errors.New("permission revoked")
		permission := func(context.Context) error {
			checks++
			if checks == 1 {
				return nil
			}
			cancel()
			return errors.Join(denied, context.Canceled)
		}
		client, server := net.Pipe()
		defer func() { _ = client.Close(); _ = server.Close() }()
		err := g.Do(ctx, permission, reserve, func(writeCtx context.Context) (Outcome, error) {
			if startErr := Start(writeCtx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			release, writeErr := AcquireWrite(writeCtx, client)
			if release != nil {
				release()
			}
			return Outcome{}, writeErr
		})
		if !errors.Is(err, ErrPermissionRevoked) || !errors.Is(err, denied) {
			t.Fatalf("error %v", err)
		}
	})
}

func TestAcquireWrite_RevokedPermission(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		path := filepath.Join(t.TempDir(), "permission")
		if err = os.WriteFile(path, []byte("approved"), 0600); err != nil {
			t.Fatal(err)
		}
		denied := errors.New("permission revoked")
		permission := func(context.Context) error {
			data, readErr := os.ReadFile(path)
			if readErr != nil || string(data) != "approved" {
				return denied
			}
			return nil
		}
		ready, proceed := make(chan struct{}), make(chan struct{})
		done := make(chan error, 1)
		client, server := net.Pipe()
		defer func() { _ = client.Close(); _ = server.Close() }()
		go func() {
			done <- g.Do(context.Background(), permission, reserve, func(ctx context.Context) (Outcome, error) {
				if startErr := Start(ctx, func() error { return nil }); startErr != nil {
					return Outcome{}, startErr
				}
				close(ready)
				<-proceed
				release, acquireErr := AcquireWrite(ctx, client)
				if release != nil {
					release()
				}
				return Outcome{}, acquireErr
			})
		}()
		<-ready
		if err = os.WriteFile(path, []byte("revoked"), 0600); err != nil {
			t.Fatal(err)
		}
		close(proceed)
		if err := <-done; !errors.Is(err, denied) {
			t.Fatalf("revocation error %v", err)
		}
	})
}

func TestStart_PausePreventsDelayedSend(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 2)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		ready := make(chan struct{})
		proceed := make(chan struct{})
		result := make(chan error, 1)
		sent := false
		go func() {
			result <- g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
				close(ready)
				<-proceed
				return Outcome{}, Start(ctx, func() error { sent = true; return nil })
			})
		}()
		<-ready
		g.stop(ErrPaused)
		close(proceed)
		if err := <-result; !errors.Is(err, ErrPaused) {
			t.Fatalf("got %v", err)
		}
		if sent {
			t.Fatal("sent after pause")
		}
	})
}

func TestStart_SessionPausePreventsDelayedSend(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, _, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		ready := make(chan struct{})
		proceed := make(chan struct{})
		result := make(chan error, 1)
		sent := false
		go func() {
			result <- s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
				close(ready)
				<-proceed
				return Outcome{}, Start(ctx, func() error { sent = true; return nil })
			})
		}()
		<-ready
		if err := s.Pause(); err != nil {
			t.Fatal(err)
		}
		close(proceed)
		if err := <-result; !errors.Is(err, ErrPaused) {
			t.Fatalf("got %v", err)
		}
		if sent {
			t.Fatal("sent after pause")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestStart_ClosePreventsDelayedSend(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, _, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		ready := make(chan struct{})
		results := make(chan error, 1)
		closed := make(chan error, 1)
		sent := false
		go func() {
			results <- s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
				close(ready)
				<-ctx.Done()
				return Outcome{}, Start(ctx, func() error { sent = true; return nil })
			})
		}()
		<-ready
		go func() { closed <- s.Close() }()
		if err := <-results; !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		if sent {
			t.Fatal("sent after close")
		}
	})
}

func TestStart_OneUseAndExpiry(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		var saved context.Context
		err = g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			saved = ctx
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			if startErr := Start(ctx, func() error { return nil }); startErr == nil {
				t.Error("duplicate start accepted")
			}
			return Outcome{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := Start(saved, func() error { return nil }); err == nil {
			t.Fatal("expired start accepted")
		}
		if err := g.Do(context.Background(), allow, reserve, func(context.Context) (Outcome, error) { return Outcome{}, nil }); err == nil {
			t.Fatal("success without start")
		}
	})
}

func TestStart_PermissionFailureCannotRetry(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		calls := 0
		denied := errors.New("denied")
		err = g.Do(context.Background(), func(context.Context) error { calls++; return denied }, reserve, func(ctx context.Context) (Outcome, error) {
			_ = Start(ctx, func() error { return nil })
			_ = Start(ctx, func() error { return nil })
			return Outcome{}, nil
		})
		if calls != 1 || !errors.Is(err, denied) {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
}

func TestStart_ReservationFailureCannotRetry(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		calls := 0
		denied := errors.New("reservation denied")
		err = g.Do(context.Background(), allow, func(context.Context, time.Time) error { calls++; return denied }, func(ctx context.Context) (Outcome, error) {
			_ = Start(ctx, func() error { return nil })
			_ = Start(ctx, func() error { return nil })
			return Outcome{}, nil
		})
		if calls != 1 || !errors.Is(err, denied) {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
}

func TestStart_AsyncReservationDrains(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, _, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		entered := make(chan struct{})
		release := make(chan struct{})
		closed := make(chan error, 1)
		result := make(chan error, 1)
		go func() {
			result <- s.Do(context.Background(), allow, func(ctx context.Context, _ time.Time) error {
				close(entered)
				<-ctx.Done()
				<-release
				return ctx.Err()
			}, func(ctx context.Context) (Outcome, error) {
				go func() { _ = Start(ctx, func() error { return nil }) }()
				<-entered
				return Outcome{}, nil
			})
		}()
		<-entered
		go func() { closed <- s.Close() }()
		synctest.Wait()
		select {
		case err := <-closed:
			t.Fatalf("closed before reservation drained: %v", err)
		default:
		}
		close(release)
		if err := <-result; err == nil {
			t.Fatal("unfinished start returned success")
		}
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
	})
}

func TestStart_DelayedStartsStayPaced(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 2)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		ready := make(chan struct{}, 2)
		release := make(chan struct{})
		results := make(chan error, 2)
		var mu sync.Mutex
		var starts []time.Time
		for range 2 {
			go func() {
				results <- g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
					ready <- struct{}{}
					<-release
					return Outcome{}, Start(ctx, func() error { mu.Lock(); starts = append(starts, time.Now()); mu.Unlock(); return nil })
				})
			}()
		}
		<-ready
		<-ready
		close(release)
		for range 2 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		if len(starts) != 2 || starts[1].Sub(starts[0]) < time.Second/16 {
			t.Fatalf("starts %v", starts)
		}
	})
}
