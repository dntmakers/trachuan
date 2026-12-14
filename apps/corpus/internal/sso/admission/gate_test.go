package admission

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func inWindow(t *testing.T, f func(*testing.T)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(19*time.Hour + 2*time.Second) //nolint:forbidigo // Move the synthetic clock into the admission window.
		f(t)
	})
}

type observedDeadlineConn struct {
	net.Conn
	deadline time.Time
}

func (c *observedDeadlineConn) SetWriteDeadline(deadline time.Time) error {
	c.deadline = deadline
	return c.Conn.SetWriteDeadline(deadline)
}

func TestGate_WriteGuardedClose(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		time.Sleep(4*time.Hour - 4*time.Second) //nolint:forbidigo // Move the synthetic clock near the guarded close.
		client, server := net.Pipe()
		defer func() { _ = client.Close(); _ = server.Close() }()
		conn := &observedDeadlineConn{Conn: client}
		err = g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			release, writeErr := AcquireWrite(ctx, conn)
			if writeErr != nil {
				return Outcome{}, writeErr
			}
			deadline, _ := ctx.Deadline()
			if !conn.deadline.Equal(deadline) || time.Until(conn.deadline) != time.Second {
				t.Errorf("deadline %v, context %v", conn.deadline, deadline)
			}
			release()
			return Outcome{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

type failedDeadlineConn struct{ net.Conn }

func (failedDeadlineConn) SetWriteDeadline(time.Time) error { return errors.New("deadline failure") }

func TestGate_WriteDeadlineFailure(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		client, server := net.Pipe()
		defer func() { _ = client.Close(); _ = server.Close() }()
		err = g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			release, writeErr := AcquireWrite(ctx, failedDeadlineConn{client})
			if release != nil {
				release()
				t.Error("accepted failed deadline")
			}
			return Outcome{}, writeErr
		})
		if !errors.Is(err, ErrWriteDeadline) {
			t.Fatalf("deadline failure: %v", err)
		}
	})
}

func TestGate_PauseWriteRace(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 2)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		client, server := net.Pipe()
		defer func() { _ = server.Close() }()
		registered := make(chan struct{})
		writeReturned := make(chan struct{})
		allowRelease := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			result <- g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
				if e := Start(ctx, func() error { return nil }); e != nil {
					return Outcome{}, e
				}
				release, e := AcquireWrite(ctx, client)
				if e != nil {
					return Outcome{}, e
				}
				close(registered)
				_, e = client.Write([]byte("data"))
				close(writeReturned)
				<-allowRelease
				release()
				return Outcome{}, e
			})
		}()
		<-registered
		paused := make(chan struct{})
		go func() { g.stop(ErrPaused); close(paused) }()
		synctest.Wait()
		select {
		case <-writeReturned:
		default:
			_ = server.Close()
			<-writeReturned
			close(allowRelease)
			<-paused
			resultErr := <-result
			t.Fatalf("pause did not close the registered writer: %v", resultErr)
		}
		select {
		case <-paused:
			t.Fatal("pause returned before writer drained")
		default:
		}
		close(allowRelease)
		<-paused
		if err := <-result; !errors.Is(err, ErrPaused) {
			t.Fatalf("got %v", err)
		}
		if err := g.Do(context.Background(), allow, reserve, func(context.Context) (Outcome, error) { t.Error("started after pause"); return Outcome{}, nil }); !errors.Is(err, ErrPaused) {
			t.Fatalf("later: %v", err)
		}
	})
}

func TestGate_PauseBeforeWriteRegistration(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		client, server := net.Pipe()
		defer func() { _ = client.Close(); _ = server.Close() }()
		ready, proceed := make(chan struct{}), make(chan struct{})
		result := make(chan error, 1)
		go func() {
			result <- g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
				if err := Start(ctx, func() error { return nil }); err != nil {
					return Outcome{}, err
				}
				close(ready)
				<-proceed
				release, err := AcquireWrite(ctx, client)
				if release != nil {
					release()
					t.Error("registered after pause")
				}
				return Outcome{}, err
			})
		}()
		<-ready
		g.stop(ErrPaused)
		close(proceed)
		if err := <-result; !errors.Is(err, ErrPaused) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestGate_WriteTurnsPaced(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 2)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		ready := make(chan int, 2)
		proceed := []chan struct{}{make(chan struct{}), make(chan struct{})}
		writes := make(chan struct {
			id int
			at time.Time
		}, 2)
		results := make(chan error, 2)
		for i := range 2 {
			go func() {
				client, server := net.Pipe()
				defer func() { _ = client.Close(); _ = server.Close() }()
				results <- g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
					if err := Start(ctx, func() error { return nil }); err != nil {
						return Outcome{}, err
					}
					ready <- i
					<-proceed[i]
					release, err := AcquireWrite(ctx, client)
					if err != nil {
						return Outcome{}, err
					}
					writes <- struct {
						id int
						at time.Time
					}{i, time.Now()}
					release()
					return Outcome{}, nil
				})
			}()
		}
		<-ready
		<-ready
		close(proceed[1])
		first := <-writes
		close(proceed[0])
		second := <-writes
		if first.id != 1 || second.id != 0 || second.at.Sub(first.at) < g.interval {
			t.Fatalf("writes %+v %+v", first, second)
		}
		for range 2 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestGate_PacesAndBounds(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 2)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		var mu sync.Mutex
		var starts []time.Time
		active, peak := 0, 0
		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() {
				err := g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
					if err := Start(ctx, func() error {
						mu.Lock()
						starts = append(starts, time.Now())
						active++
						if active > peak {
							peak = active
						}
						mu.Unlock()
						return nil
					}); err != nil {
						return Outcome{}, err
					}
					time.Sleep(200 * time.Millisecond) //nolint:forbidigo // Exercise concurrency using synthetic time.
					mu.Lock()
					active--
					mu.Unlock()
					return Outcome{}, nil
				})
				if err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if len(starts) != 6 || peak != 2 {
			t.Fatalf("starts %d peak %d", len(starts), peak)
		}
		for i := 1; i < len(starts); i++ {
			if starts[i].Sub(starts[i-1]) < time.Second/16 {
				t.Fatalf("unpaced starts: %v", starts)
			}
		}
	})
}

func TestGate_RefusalCancelsActive(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 2)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		started := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			result <- g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
				if startErr := Start(ctx, func() error { close(started); return nil }); startErr != nil {
					return Outcome{}, startErr
				}
				<-ctx.Done()
				return Outcome{}, context.Cause(ctx)
			})
		}()
		<-started
		err = g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			return Outcome{Status: 403}, nil
		})
		if !errors.Is(err, ErrPaused) {
			t.Fatalf("refusal: %v", err)
		}
		if err = <-result; !errors.Is(err, ErrPaused) {
			t.Fatalf("active: %v", err)
		}
		if err = g.Do(context.Background(), allow, reserve, nil); !errors.Is(err, ErrPaused) {
			t.Fatalf("later: %v", err)
		}
	})
}

func TestGate_WindowCloseCancels(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 16)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		time.Sleep(4*time.Hour - 4*time.Second) //nolint:forbidigo // Move the synthetic clock near closing.
		err = g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			<-ctx.Done()
			return Outcome{}, context.Cause(ctx)
		})
		if !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("got %v", err)
		}
	})
}

func allow(context.Context) error              { return nil }
func reserve(context.Context, time.Time) error { return nil }
