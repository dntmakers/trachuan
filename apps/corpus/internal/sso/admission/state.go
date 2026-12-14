package admission

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type state struct {
	Version          int       `json:"version"`
	HighWater        time.Time `json:"high_water"`
	Open             bool      `json:"open"`
	Paused           bool      `json:"paused"`
	RetryAfter       time.Time `json:"retry_after"`
	RetryAfterReview bool      `json:"retry_after_review,omitempty"`
	NotBefore        time.Time `json:"not_before"`
	RPS              int       `json:"rps"`
	Concurrency      int       `json:"concurrency"`
	Profile          string    `json:"profile"`
}

func privateDir(dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return errors.New("state directory must be an absolute clean path")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("stat directory: %w", err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode()&(os.ModePerm|os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0700 || st.Uid != uint32(os.Geteuid()) {
		return errors.New("unsafe state directory")
	}
	return nil
}

func openPrivate(path string, flags int) (*os.File, error) {
	fd, err := syscall.Open(path, flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, fmt.Errorf("open private file: %w", err)
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat private file: %w", err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode()&(os.ModePerm|os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0600 || st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 {
		_ = f.Close()
		return nil, errors.New("unsafe private file")
	}
	return f, nil
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open state directory: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync state directory: %w", err)
	}
	return nil
}

func Initialize(dir string) error {
	if err := CheckLegacy(dir); err != nil {
		return err
	}
	if err := privateDir(dir); err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("resolve directory: %w", err)
	}
	lock, err := openPrivate(filepath.Join(dir, "sso.lock"), syscall.O_CREAT|syscall.O_EXCL|syscall.O_RDWR)
	if err != nil {
		return err
	}
	if syncErr := lock.Sync(); syncErr != nil {
		_ = lock.Close()
		return fmt.Errorf("sync lock: %w", syncErr)
	}
	if closeErr := lock.Close(); closeErr != nil {
		return fmt.Errorf("close lock: %w", closeErr)
	}
	f, err := openPrivate(filepath.Join(dir, "sso-state.json"), syscall.O_CREAT|syscall.O_EXCL|syscall.O_WRONLY)
	if err != nil {
		return err
	}
	data, err := json.Marshal(state{Version: 1, HighWater: time.Now().UTC()})
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("initialize state: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("close state: %w", closeErr)
	}
	return syncDir(dir)
}

func readState(dir string) (state, error) {
	var value state
	f, err := openPrivate(filepath.Join(dir, "sso-state.json"), syscall.O_RDONLY)
	if err != nil {
		return value, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return value, fmt.Errorf("read state: %w", err)
	}
	if len(data) > 65536 {
		return value, errors.New("state too large")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if decodeErr := d.Decode(&value); decodeErr != nil {
		return value, fmt.Errorf("decode state: %w", decodeErr)
	}
	if decodeErr := d.Decode(new(any)); !errors.Is(decodeErr, io.EOF) {
		return value, errors.New("trailing state data")
	}
	canonical, err := json.Marshal(value)
	if err != nil || !bytes.Equal(canonical, data) {
		return value, errors.New("noncanonical state")
	}
	if value.Version != 1 || value.HighWater.IsZero() || len(value.Profile) > 128 || value.RPS < 0 || value.RPS > 16 || value.Concurrency < 0 || value.Concurrency > 16 || (value.RPS == 0) != (value.Concurrency == 0) || (value.RPS == 0) != (value.Profile == "") {
		return value, errors.New("invalid state")
	}
	return value, nil
}

func writeState(dir string, value state) error {
	if _, err := readState(dir); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	f, err := os.CreateTemp(dir, ".sso-state-*")
	if err != nil {
		return fmt.Errorf("create state: %w", err)
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("close state: %w", closeErr)
	}
	if err := os.Rename(name, filepath.Join(dir, "sso-state.json")); err != nil {
		return fmt.Errorf("replace state: %w", err)
	}
	return syncDir(dir)
}
