package admission

import (
	"context"
	"errors"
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
