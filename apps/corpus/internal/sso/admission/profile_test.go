package admission

import (
	"testing"
	"time"
)

func TestGate_ProfileBounds(t *testing.T) {
	for _, cfg := range []Config{{0, 1, "x"}, {17, 1, "x"}, {1, 0, "x"}, {1, 17, "x"}} {
		if _, err := newGate(cfg.RPS, cfg.Concurrency); err == nil {
			t.Fatalf("accepted %+v", cfg)
		}
	}
}

func TestSession_LongestRetryAfter(t *testing.T) {
	s, dir, cfg := freshSession(t)
	if err := s.record(Outcome{RetryAfter: []RetryAfter{{Value: "60", ReceivedAt: time.Now()}}}); err != nil {
		t.Fatal(err)
	}
	first := s.state.RetryAfter
	if err := s.record(Outcome{RetryAfter: []RetryAfter{{Value: "1", ReceivedAt: time.Now()}}}); err != nil {
		t.Fatal(err)
	}
	if !s.state.RetryAfter.Equal(first) {
		t.Fatal("shortened deadline")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if s.gate.next.Before(first) {
		t.Fatal("deadline not retained")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSession_ProfileTransitionRequiresApproval(t *testing.T) {
	s, dir, _ := freshSession(t)
	cfg := Config{RPS: 4, Concurrency: 4, Profile: "reviewed"}
	if err := s.SetProfile(cfg, true); err == nil {
		t.Fatal("changed active profile")
	}
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProfile(cfg, false); err == nil {
		t.Fatal("accepted unapproved profile")
	}
	if err := s.SetProfile(cfg, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
