//go:build integration && faultinject

package proof

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func buildCorpus(target string) error {
	cmd := exec.Command("go", "build", "-tags", "faultinject", "-o", target, "./cmd/corpus")
	cmd.Dir = filepath.Join("..", "..")
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=path")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build proof binary: %w", err)
	}
	return nil
}

func proofBinary(dir string, build func(target string) error) (string, func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, fmt.Errorf("create proof binary directory: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(dir, "build.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", nil, fmt.Errorf("open proof build lock: %w", err)
	}
	defer func() { _ = lock.Close() }()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return "", nil, fmt.Errorf("lock proof build: %w", err)
	}
	if err = pruneRuns(dir, filepath.Glob); err != nil {
		return "", nil, err
	}
	shared := filepath.Join(dir, "corpus")
	if err = build(shared); err != nil {
		return "", nil, err
	}
	run, err := os.MkdirTemp(dir, "run-")
	if err != nil {
		return "", nil, fmt.Errorf("create proof run directory: %w", err)
	}
	held, err := os.Open(run)
	if err != nil {
		_ = os.RemoveAll(run)
		return "", nil, fmt.Errorf("open proof run directory: %w", err)
	}
	release := func() {
		_ = os.RemoveAll(run)
		_ = held.Close()
	}
	binary := filepath.Join(run, "corpus")
	if err = unix.Flock(int(held.Fd()), unix.LOCK_SH); err == nil {
		err = os.Link(shared, binary)
	}
	if err != nil {
		release()
		return "", nil, fmt.Errorf("pin proof binary: %w", err)
	}
	return binary, release, nil
}

func pruneRuns(dir string, list func(pattern string) ([]string, error)) error {
	runs, err := list(filepath.Join(dir, "run-*"))
	if err != nil {
		return fmt.Errorf("list proof runs: %w", err)
	}
	for _, run := range runs {
		held, err := os.Open(run)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("open proof run: %w", err)
		}
		err = unix.Flock(int(held.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			err = os.RemoveAll(run)
		} else if errors.Is(err, unix.EWOULDBLOCK) {
			err = nil
		}
		_ = held.Close()
		if err != nil {
			return fmt.Errorf("prune proof run: %w", err)
		}
	}
	return nil
}
