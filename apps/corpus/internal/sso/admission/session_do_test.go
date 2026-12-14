package admission

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSession_DoSuccess(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, _, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		called := false
		if err := s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			err := Start(ctx, func() error { called = true; return nil })
			return Outcome{Status: 200}, err
		}); err != nil {
			t.Fatal(err)
		}
		if !called {
			t.Fatal("transfer not called")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSession_DoDenialPersists(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, dir, cfg := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		err := s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			err := Start(ctx, func() error { return nil })
			return Outcome{Status: 403}, err
		})
		if !errors.Is(err, ErrPaused) {
			t.Fatalf("denial %v", err)
		}
		if closeErr := s.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		s, err = Open(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		if !errors.Is(s.gateError(), ErrPaused) {
			t.Fatal("pause lost")
		}
		if closeErr := s.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	})
}

func TestSession_DoDenialPreservesWindowAndRecordErrors(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, _, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		err := s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			return Outcome{Status: 429, RetryAfter: []RetryAfter{{Value: "invalid", ReceivedAt: time.Now()}}}, ErrWindowClosed
		})
		if !errors.Is(err, ErrPaused) || !errors.Is(err, ErrWindowClosed) || !strings.Contains(err.Error(), "invalid retry-after") {
			t.Fatalf("lost denial, window, or record error: %v", err)
		}
		if closeErr := s.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	})
}

func TestSession_DoMarkerLoss(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, dir, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		if err := os.Remove(filepath.Join(dir, "sso-open")); err != nil {
			t.Fatal(err)
		}
		called := false
		err := s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			return Outcome{}, Start(ctx, func() error { called = true; return nil })
		})
		if err == nil || called {
			t.Fatalf("marker loss: called=%v err=%v", called, err)
		}
		if closeErr := s.Close(); closeErr == nil {
			t.Fatal("expected close failure")
		}
	})
}
