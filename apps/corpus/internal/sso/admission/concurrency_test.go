package admission

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"
)

func TestGate_SixteenTransfersClose(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 16)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		time.Sleep(4*time.Hour - 6*time.Second) //nolint:forbidigo // Advance synthetic time near closing.
		started := make(chan struct{}, 16)
		results := make(chan error, 16)
		for range 16 {
			go func() {
				results <- g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
					if err := Start(ctx, func() error { started <- struct{}{}; return nil }); err != nil {
						return Outcome{}, err
					}
					<-ctx.Done()
					return Outcome{}, context.Cause(ctx)
				})
			}()
		}
		for range 16 {
			<-started
		}
		for range 16 {
			if err := <-results; !errors.Is(err, ErrWindowClosed) {
				t.Errorf("got %v", err)
			}
		}
	})
}

func TestGate_LateReservationDoesNotSend(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(16, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		time.Sleep(4*time.Hour - 4*time.Second) //nolint:forbidigo // Advance synthetic time near closing.
		sent := false
		err = g.Do(context.Background(), allow, func(context.Context, time.Time) error {
			time.Sleep(2 * time.Second) //nolint:forbidigo // Advance synthetic time while reserving.
			return nil
		}, func(ctx context.Context) (Outcome, error) {
			return Outcome{}, Start(ctx, func() error { sent = true; return nil })
		})
		if sent || !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("sent %v, error %v", sent, err)
		}
	})
}

func TestGate_AttemptDeadline(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		g, err := newGate(1, 1)
		if err != nil {
			t.Fatal(err)
		}
		g.hasMonotonic = func(time.Time) bool { return true }
		start := time.Now()
		err = g.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			<-ctx.Done()
			return Outcome{}, ctx.Err()
		})
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrWindowClosed) || time.Since(start) != 30*time.Second {
			t.Fatalf("deadline %v after %v", err, time.Since(start))
		}
	})
}

func TestGate_CallbackDeadlineCause(t *testing.T) {
	for _, kind := range []string{"permission", "reservation"} {
		t.Run(kind, func(t *testing.T) {
			inWindow(t, func(t *testing.T) {
				g, err := newGate(16, 1)
				if err != nil {
					t.Fatal(err)
				}
				g.hasMonotonic = func(time.Time) bool { return true }
				time.Sleep(4*time.Hour - 4*time.Second) //nolint:forbidigo // Advance synthetic time near closing.
				blocked := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
				permission := allow
				reservation := reserve
				if kind == "permission" {
					permission = blocked
				} else {
					reservation = func(ctx context.Context, _ time.Time) error { return blocked(ctx) }
				}
				err = g.Do(context.Background(), permission, reservation, func(ctx context.Context) (Outcome, error) {
					return Outcome{}, Start(ctx, func() error { t.Error("sent after close"); return nil })
				})
				if !errors.Is(err, ErrWindowClosed) || !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("callback cause: %v", err)
				}
			})
		})
	}
}

func TestSession_ProcessLock(t *testing.T) {
	if dir := os.Getenv("ADMISSION_LOCK_TEST"); dir != "" {
		s, err := Open(dir, Config{RPS: 1, Concurrency: 1, Profile: "serial"})
		if err == nil {
			_ = s.Close()
			t.Fatal("acquired a held process lock")
		}
		return
	}
	s, dir, _ := freshSession(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestSession_ProcessLock$")
	cmd.Env = []string{"ADMISSION_LOCK_TEST=" + dir}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v: %s", err, out)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSession_TrackDrain(t *testing.T) {
	s, _, _ := freshSession(t)
	release, err := s.Track()
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	guard := testwait.Context(t, context.Background())
	for {
		s.mu.Lock()
		closing := s.closing
		s.mu.Unlock()
		if closing {
			break
		}
		if guard.Err() != nil {
			t.Fatal(guard.Err())
		}
		runtime.Gosched()
	}
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if err := s.Pause(); err == nil {
		t.Fatal("paused after close")
	}
}
