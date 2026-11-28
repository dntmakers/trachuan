package observe

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"
)

func firstSample(t *testing.T, path string, args []string) []byte {
	t.Helper()
	guard := testwait.Context(t, context.Background())
	ctx, cancel := context.WithCancel(guard)
	done := make(chan error, 1)
	go func() { done <- sampleWithTicks(ctx, args, make(chan time.Time)) }()
	finished := false
	t.Cleanup(func() {
		cancel()
		if !finished {
			select {
			case cleanupErr := <-done:
				if cleanupErr != nil {
					t.Error(cleanupErr)
				}
			case <-guard.Done():
				t.Error("sampler did not stop")
			}
		}
	})
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			if end := bytes.IndexByte(data, '\n'); end >= 0 {
				cancel()
				select {
				case err = <-done:
					finished = true
					if err != nil {
						t.Fatal(err)
					}
					return data[:end]
				case <-guard.Done():
					t.Fatal("sampler did not stop")
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case err = <-done:
			finished = true
			t.Fatalf("sampler stopped before first sample: %v", err)
		case <-guard.Done():
			t.Fatal("sampler did not write first sample")
		case <-ticker.C:
		}
	}
}
