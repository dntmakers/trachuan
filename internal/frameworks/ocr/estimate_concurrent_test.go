package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/testwait"
	"golang.org/x/sys/unix"
)

func TestEstimate_ConcurrentCleanupWaitsForTempLock(t *testing.T) {
	work := estimateTestWork(t)
	firstCreated := make(chan struct{})
	secondAttempt := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce, secondOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	var first atomic.Bool
	original := flockLedger
	flockLedger = func(fd, how int) error {
		var stat unix.Stat_t
		if err := unix.Fstat(fd, &stat); err != nil {
			return err
		}
		if stat.Mode&unix.S_IFMT == unix.S_IFREG {
			if first.CompareAndSwap(false, true) {
				close(firstCreated)
				<-release
			} else {
				secondOnce.Do(func() { close(secondAttempt) })
			}
		}
		err := original(fd, how)
		if stat.Mode&unix.S_IFMT == unix.S_IFDIR && (errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN)) {
			secondOnce.Do(func() { close(secondAttempt) })
		}
		return err
	}
	t.Cleanup(func() { flockLedger = original })
	results := make(chan error, 2)
	estimate := testEstimate(t)
	run := func() {
		results <- WriteEstimate(context.Background(), work, estimate, parse.Default())
	}
	go run()
	guard := testwait.Context(t, context.Background())
	select {
	case <-firstCreated:
	case <-guard.Done():
		t.Fatal("first writer did not create temporary")
	}
	go run()
	select {
	case <-secondAttempt:
	case <-guard.Done():
		t.Fatal("second writer did not attempt to proceed")
	}
	releaseOnce.Do(func() { close(release) })
	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Errorf("writer failed: %v", err)
			}
		case <-guard.Done():
			t.Fatal("writer blocked")
		}
	}
	files, err := filepath.Glob(filepath.Join(work, "ocr-estimates", "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatalf("estimates %v: %v", files, err)
	}
	entries, err := os.ReadDir(filepath.Join(work, "ocr-estimates"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries %v: %v", entries, err)
	}
}
