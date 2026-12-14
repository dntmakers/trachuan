package admission

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestSession_CrashedParallelStepsDown(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	cfg := Config{RPS: 4, Concurrency: 4, Profile: "parallel"}
	s, openErr := Open(dir, cfg)
	if openErr != nil {
		t.Fatal(openErr)
	}
	if closeErr := s.lock.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	s, openErr = Open(dir, cfg)
	if openErr != nil {
		t.Fatal(openErr)
	}
	if profileErr := s.SetProfile(Config{RPS: 5, Concurrency: 1, Profile: "serial"}, true); profileErr == nil {
		t.Fatal("increased crash rate")
	}
	if profileErr := s.SetProfile(Config{RPS: 2, Concurrency: 2, Profile: "parallel2"}, true); profileErr == nil {
		t.Fatal("accepted parallel recovery")
	}
	release, trackErr := s.Track()
	if trackErr != nil {
		t.Fatal(trackErr)
	}
	if profileErr := s.SetProfile(Config{RPS: 2, Concurrency: 1, Profile: "serial"}, true); profileErr == nil {
		t.Fatal("changed profile with an active reference")
	}
	release()
	if err := s.SetProfile(Config{RPS: 2, Concurrency: 1, Profile: "serial"}, true); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.gateError(), ErrPaused) {
		t.Fatal("transition resumed session")
	}
	if err := s.Resume(true); err != nil {
		t.Fatal(err)
	}
	want := s.takeover.Add(30*time.Second + time.Second/2)
	if s.gate.next.Before(want) {
		t.Fatalf("got %v want at least %v", s.gate.next, want)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, openErr = Open(dir, Config{RPS: 2, Concurrency: 1, Profile: "serial"})
	if openErr != nil {
		t.Fatal(openErr)
	}
	if s.gate.next.Before(want) {
		t.Fatal("recovery wait lost")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSession_CrashKeepsLongerRetryDeadline(t *testing.T) {
	s, dir, cfg := freshSession(t)
	if err := s.record(Outcome{RetryAfter: []RetryAfter{{Value: "90", ReceivedAt: time.Now()}}}); err != nil {
		t.Fatal(err)
	}
	deadline := s.state.RetryAfter
	if err := s.lock.Close(); err != nil {
		t.Fatal(err)
	}
	s, openErr := Open(dir, cfg)
	if openErr != nil {
		t.Fatal(openErr)
	}
	if err := s.Resume(true); err != nil {
		t.Fatal(err)
	}
	if s.gate.next.Before(deadline) {
		t.Fatal("recovery shortened retry deadline")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, openErr = Open(dir, cfg)
	if openErr != nil {
		t.Fatal(openErr)
	}
	if s.gate.next.Before(deadline) {
		t.Fatal("handoff shortened retry deadline")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStart_ChecksClockAfterPermission(t *testing.T) {
	for _, mode := range []string{"rollback", "window"} {
		t.Run(mode, func(t *testing.T) {
			inWindow(t, func(t *testing.T) {
				g, err := newGate(16, 1)
				if err != nil {
					t.Fatal(err)
				}
				g.hasMonotonic = func(time.Time) bool { return true }
				reserved := false
				permission := func(context.Context) error {
					if mode == "rollback" {
						g.last = time.Now().Add(time.Second)
					} else {
						g.location = time.FixedZone("closed", 0)
					}
					return nil
				}
				err = g.Do(context.Background(), permission, func(context.Context, time.Time) error { reserved = true; return nil }, func(ctx context.Context) (Outcome, error) { return Outcome{}, Start(ctx, func() error { return nil }) })
				want := ErrClock
				if mode == "window" {
					want = ErrWindowClosed
				}
				if reserved || !errors.Is(err, want) {
					t.Fatalf("reserved=%v err=%v", reserved, err)
				}
			})
		})
	}
}

func TestSession_ClockFailureRetainsMarker(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, dir, cfg := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		err := s.Do(context.Background(), func(context.Context) error { s.gate.last = time.Now().Add(time.Second); return nil }, reserve, func(ctx context.Context) (Outcome, error) { return Outcome{}, Start(ctx, func() error { return nil }) })
		if !errors.Is(err, ErrClock) {
			t.Fatalf("got %v", err)
		}
		if closeErr := s.Close(); !errors.Is(closeErr, ErrClock) {
			t.Fatalf("close %v", closeErr)
		}
		s, err = Open(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		if !errors.Is(s.gateError(), ErrPaused) {
			t.Fatal("clock failure cleared marker")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	})
}
