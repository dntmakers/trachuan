package admission

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func freshSession(t *testing.T) (*Session, string, Config) {
	t.Helper()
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
	return s, dir, cfg
}

func TestSession_TrackLifecycle(t *testing.T) {
	s, _, _ := freshSession(t)
	release, err := s.Track()
	if err != nil {
		t.Fatal(err)
	}
	if s.active != 1 {
		t.Fatal("reference not held")
	}
	release()
	release()
	if s.active != 0 {
		t.Fatal("reference not released once")
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if _, err := s.Track(); err == nil {
		t.Fatal("closed session tracked")
	}
}

func TestSession_UnreconciledCloseKeepsMarker(t *testing.T) {
	s, dir, cfg := freshSession(t)
	if err := s.lock.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	s, err = Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.gateError(), ErrPaused) {
		t.Fatal("crash marker lost")
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestSession_RecoveryDelaySurvivesHandoff(t *testing.T) {
	s, dir, cfg := freshSession(t)
	if err := s.lock.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if resumeErr := s.Resume(true); resumeErr != nil {
		t.Fatal(resumeErr)
	}
	deadline := s.takeover.Add(30 * time.Second)
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	s, err = Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if s.gate.next.Before(deadline) {
		t.Fatal("recovery wait lost on handoff")
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestSession_RetryAfterStopsCurrentSession(t *testing.T) {
	s, _, _ := freshSession(t)
	if err := s.record(Outcome{RetryAfter: []RetryAfter{{Value: "60", ReceivedAt: time.Now()}}}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.gateError(), ErrPaused) {
		t.Fatal("retry-after did not block dispatch")
	}
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestSession_ExternalMarkerLoss(t *testing.T) {
	s, dir, _ := freshSession(t)
	if err := os.Remove(filepath.Join(dir, "sso-open")); err != nil {
		t.Fatal(err)
	}
	if err := s.Pause(); err == nil {
		t.Fatal("accepted removed marker")
	}
	if err := s.Close(); err == nil {
		t.Fatal("closed after marker loss")
	}
}

func TestSession_RejectsNoncanonicalState(t *testing.T) {
	s, dir, cfg := freshSession(t)
	if closeErr := s.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	p := filepath.Join(dir, "sso-state.json")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	data = append([]byte(" "), data...)
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, cfg); err == nil {
		t.Fatal("accepted noncanonical record")
	}
}
