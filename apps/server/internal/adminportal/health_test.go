package adminportal

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeHealthClock struct {
	now   time.Time
	ticks chan time.Time
}

func (c *fakeHealthClock) Now() time.Time                                        { return c.now }
func (c *fakeHealthClock) Ticks(context.Context, time.Duration) <-chan time.Time { return c.ticks }

func TestHealthRun_ObservesHoldOnTick(t *testing.T) {
	dir := t.TempDir()
	clock := &fakeHealthClock{now: time.Unix(1900000000, 0), ticks: make(chan time.Time)}
	path := filepath.Join(dir, "health.json")
	h := NewHealth(path, clock)
	ctx, cancel := context.WithCancel(context.Background())
	called := make(chan struct{})
	done := make(chan struct{})
	if err := os.Mkdir(filepath.Join(dir, "holds"), 0700); err != nil {
		t.Fatal(err)
	}
	go func() {
		h.Run(ctx, func(context.Context) (string, string) {
			status, reason := selectHealth(readHolds(filepath.Join(dir, "holds")))
			called <- struct{}{}
			return status, reason
		})
		close(done)
	}()
	<-called
	if err := os.WriteFile(filepath.Join(dir, "holds", "operator-hold"), []byte("held\n"), 0600); err != nil {
		t.Fatal(err)
	}
	clock.ticks <- clock.now.Add(5 * time.Second)
	<-called
	cancel()
	<-done
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "held" || result.Reason != "operator" {
		t.Fatalf("got %+v", result)
	}
}

func TestHealth_HeartbeatAfterThirtySeconds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "health.json")
	now := time.Unix(1900000000, 0)
	clock := &fakeHealthClock{now: now, ticks: make(chan time.Time)}
	ctx, cancel := context.WithCancel(context.Background())
	called, done := make(chan struct{}), make(chan struct{})
	go func() {
		NewHealth(path, clock).Run(ctx, func(context.Context) (string, string) { called <- struct{}{}; return "ok", "ready" })
		close(done)
	}()
	<-called
	for i := 1; i <= 6; i++ {
		clock.ticks <- now.Add(time.Duration(i) * 5 * time.Second)
		<-called
	}
	cancel()
	<-done
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		CheckedAt time.Time `json:"checked_at"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if !result.CheckedAt.Equal(now.Add(30 * time.Second)) {
		t.Fatalf("heartbeat %v", result.CheckedAt)
	}
}

func TestHealth_StartupFailures(t *testing.T) {
	for _, reason := range []string{"configuration", "socket"} {
		t.Run(reason, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "health.json")
			clock := &fakeHealthClock{now: time.Unix(1900000000, 0), ticks: make(chan time.Time)}
			h := NewHealth(path, clock)
			ctx, cancel := context.WithCancel(context.Background())
			called := make(chan struct{})
			done := make(chan struct{})
			go func() {
				h.Run(ctx, func(context.Context) (string, string) { called <- struct{}{}; return "failed", reason })
				close(done)
			}()
			<-called
			cancel()
			<-done
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Status string `json:"status"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(data, &result); err != nil {
				t.Fatal(err)
			}
			if result.Status != "failed" || result.Reason != reason {
				t.Fatalf("got %+v", result)
			}
		})
	}
}

func TestPortalHealth_ReadinessAndKeys(t *testing.T) {
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{Ready: func(context.Context) error { return nil }, Keys: testKeys{key: &rsa.PublicKey{}}})
	if err != nil {
		t.Fatal(err)
	}
	if status, reason := p.EvaluateHealth(context.Background()); status != "ok" || reason != "ready" {
		t.Fatalf("%s/%s", status, reason)
	}
	p.deps.Ready = func(context.Context) error { return errors.New("unavailable") }
	if status, reason := p.EvaluateHealth(context.Background()); status != "failed" || reason != "database" {
		t.Fatalf("%s/%s", status, reason)
	}
	p.deps.Ready = func(context.Context) error { return nil }
	p.deps.Keys = nil
	if status, reason := p.EvaluateHealth(context.Background()); status != "failed" || reason != "keys" {
		t.Fatalf("%s/%s", status, reason)
	}
}

func TestHealthReason_Precedence(t *testing.T) {
	reasons := []string{"configuration", "socket", "database", "keys", "holds", "connector_secret", "restore", "operator", "deploy"}
	for i, first := range reasons {
		for _, second := range reasons[i+1:] {
			t.Run(first+"_"+second, func(t *testing.T) {
				status, reason := selectHealth(map[string]bool{first: true, second: true})
				wantStatus := "failed"
				if first == "restore" || first == "operator" || first == "deploy" {
					wantStatus = "held"
				}
				if status != wantStatus || reason != first {
					t.Fatalf("got %s/%s, want %s/%s", status, reason, wantStatus, first)
				}
			})
		}
	}
	status, reason := selectHealth(nil)
	if status != "ok" || reason != "ready" {
		t.Fatalf("got %s/%s", status, reason)
	}
}
