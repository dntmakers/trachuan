package build

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"testing"
)

func TestCheckDisk_RejectsInsufficient(t *testing.T) {
	if err := checkDisk(t.TempDir(), math.MaxUint64); err == nil {
		t.Fatal("accepted insufficient disk")
	}
}

func TestCheckDisks_RejectsMissingDatabasePath(t *testing.T) {
	cfg := Config{DatabaseDiskPath: filepath.Join(t.TempDir(), "missing"), diskCheck: func(string, uint64) error { return nil }}
	if err := cfg.checkDisks(t.TempDir(), 0); err == nil {
		t.Fatal("accepted missing database disk path")
	}
}

func TestDiskLimits_DefaultAndConfigured(t *testing.T) {
	cfg := Config{}
	if cfg.beforeBytes() != 30<<30 || cfg.duringBytes() != 10<<30 {
		t.Fatal("wrong defaults")
	}
	cfg.MinFreeBeforeBytes, cfg.MinFreeDuringBytes = 123, 45
	if cfg.beforeBytes() != 123 || cfg.duringBytes() != 45 {
		t.Fatal("configured thresholds ignored")
	}
}

func TestCheckDisks_RequiresDatabasePath(t *testing.T) {
	if err := (Config{}).checkDisks(t.TempDir(), 1); err == nil {
		t.Fatal("accepted an empty database disk path")
	}
}

func TestWatchError_PreservesDiskFailure(t *testing.T) {
	diskErr := errors.New("disk full")
	for _, result := range []error{context.Canceled, fmt.Errorf("restore: %w", context.Canceled)} {
		got := watchError(result, diskErr)
		if !errors.Is(got, diskErr) || errors.Is(got, context.Canceled) {
			t.Fatalf("got %v", got)
		}
	}
}

func TestWatchError_SameFailureOnce(t *testing.T) {
	diskErr := errors.New("disk full")
	if got := watchError(diskErr, diskErr); got != diskErr {
		t.Fatalf("got %v", got)
	}
	wrapped := fmt.Errorf("restore: %w", diskErr)
	if got := watchError(wrapped, diskErr); got != wrapped {
		t.Fatalf("got %v", got)
	}
}

func TestWatchError_KeepsCallbackFailureWithWatchFailure(t *testing.T) {
	restoreErr := errors.New("pg_restore failed")
	diskErr := errors.New("disk full")
	got := watchError(restoreErr, diskErr)
	if !errors.Is(got, restoreErr) || !errors.Is(got, diskErr) {
		t.Fatalf("got %v", got)
	}
	if got := watchError(restoreErr, context.Canceled); got != restoreErr {
		t.Fatalf("cancellation replaced the callback error: %v", got)
	}
	if got := watchError(nil, diskErr); got != diskErr {
		t.Fatalf("got %v", got)
	}
}
