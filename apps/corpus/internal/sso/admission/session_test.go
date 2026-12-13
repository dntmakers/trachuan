package admission

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSession_LockAndPause(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	cfg := Config{RPS: 1, Concurrency: 1, Profile: "serial"}
	s, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, secondErr := Open(dir, cfg); secondErr == nil {
		t.Fatal("second owner acquired lock")
	}
	if pauseErr := s.Pause(); pauseErr != nil {
		t.Fatal(pauseErr)
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	s, err = Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.gateError(), ErrPaused) {
		t.Fatal("pause not retained")
	}
	if err := s.Resume(true); err != nil {
		t.Fatal(err)
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestSession_CrashRequiresResume(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	cfg := Config{RPS: 1, Concurrency: 1, Profile: "serial"}
	s, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if closeErr := s.lock.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	s, err = Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.gateError(), ErrPaused) {
		t.Fatal("crash not blocked")
	}
	if err := s.Resume(false); err == nil {
		t.Fatal("unreconciled crash resumed")
	}
	if err := s.Resume(true); err != nil {
		t.Fatal(err)
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestSession_CorruptState(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sso-state.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, Config{RPS: 1, Concurrency: 1, Profile: "serial"}); err == nil {
		t.Fatal("accepted corrupt state")
	}
}
