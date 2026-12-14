package admission

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type Status struct {
	Paused           bool
	Crashed          bool
	RetryAfter       time.Time
	RetryAfterReview bool
	NotBefore        time.Time
	HighWater        time.Time
	RPS              int
	Concurrency      int
	Profile          string
}

func Inspect(dir string) (Status, error) {
	if err := CheckLegacy(dir); err != nil {
		return Status{}, err
	}
	if err := privateDir(dir); err != nil {
		return Status{}, err
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Status{}, fmt.Errorf("resolve directory: %w", err)
	}
	lock, held, err := acquireStatusLock(dir)
	if err != nil {
		return Status{}, err
	}
	value, markerExists, readErr := readStatusSnapshot(dir)
	if lock != nil {
		if closeErr := lock.Close(); closeErr != nil {
			return Status{}, errors.Join(readErr, fmt.Errorf("close session lock: %w", closeErr))
		}
	}
	if readErr != nil {
		return Status{}, readErr
	}
	return Status{Paused: value.Paused, Crashed: crashedWithSnapshot(held, value.Open, markerExists), RetryAfter: value.RetryAfter, RetryAfterReview: value.RetryAfterReview, NotBefore: value.NotBefore, HighWater: value.HighWater, RPS: value.RPS, Concurrency: value.Concurrency, Profile: value.Profile}, nil
}

func crashedWithSnapshot(held, open, marker bool) bool {
	return held && (open || marker)
}

func readStatusSnapshot(dir string) (state, bool, error) {
	value, err := readState(dir)
	if err != nil {
		return state{}, false, err
	}
	marker, markerErr := openPrivate(filepath.Join(dir, "sso-open"), syscall.O_RDONLY)
	markerExists := markerErr == nil
	if markerErr != nil && !errors.Is(markerErr, os.ErrNotExist) {
		return state{}, false, markerErr
	}
	if markerExists {
		info, statErr := marker.Stat()
		closeErr := marker.Close()
		if statErr != nil {
			return state{}, false, fmt.Errorf("stat marker: %w", statErr)
		}
		if closeErr != nil {
			return state{}, false, fmt.Errorf("close marker: %w", closeErr)
		}
		if info.Size() != 0 {
			return state{}, false, errors.New("invalid open marker")
		}
	}
	return value, markerExists, nil
}

func acquireStatusLock(dir string) (*os.File, bool, error) {
	lock, err := openPrivate(filepath.Join(dir, "sso.lock"), syscall.O_RDONLY)
	if err != nil {
		return nil, false, err
	}
	lockErr := syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if lockErr == nil {
		return lock, true, nil
	}
	closeErr := lock.Close()
	if closeErr != nil {
		return nil, false, fmt.Errorf("close session lock: %w", closeErr)
	}
	if errors.Is(lockErr, syscall.EWOULDBLOCK) || errors.Is(lockErr, syscall.EAGAIN) {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("probe session lock: %w", lockErr)
}
