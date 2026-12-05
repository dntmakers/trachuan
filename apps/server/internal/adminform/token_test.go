package adminform

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokens_Consume(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	b := Binding{Issuer: "issuer", Audience: "audience", Subject: "subject", Email: "owner@example.com", Route: "/allowlist/revoke", TargetID: 42}
	t.Run("single use and binding", func(t *testing.T) {
		s := New(clock, rand.Reader)
		token, err := s.Issue(b, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		variants := []Binding{b, b, b, b, b, b}
		variants[0].Issuer += "x"
		variants[1].Audience += "x"
		variants[2].Subject += "x"
		variants[3].Email += "x"
		variants[4].Route += "x"
		variants[5].TargetID++
		for _, v := range variants {
			if !errors.Is(s.Consume(token, v), ErrInvalidToken) {
				t.Fatal("mismatched binding accepted")
			}
		}
		if err := s.Consume(token, b); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(s.Consume(token, b), ErrInvalidToken) {
			t.Fatal("replay accepted")
		}
	})
	t.Run("expiry", func(t *testing.T) {
		for _, expiry := range []time.Duration{time.Minute, 10 * time.Minute} {
			current := now
			s := New(func() time.Time { return current }, rand.Reader)
			token, err := s.Issue(b, now.Add(expiry))
			if err != nil {
				t.Fatal(err)
			}
			if expiry > 5*time.Minute {
				expiry = 5 * time.Minute
			}
			current = now.Add(expiry)
			if !errors.Is(s.Consume(token, b), ErrInvalidToken) {
				t.Fatal("expired token accepted")
			}
		}
		s := New(clock, rand.Reader)
		if _, err := s.Issue(b, now); !errors.Is(err, ErrInvalidToken) {
			t.Fatal("expired assertion accepted")
		}
	})
	t.Run("concurrent", func(t *testing.T) {
		s := New(clock, rand.Reader)
		token, err := s.Issue(b, now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var successes atomic.Int32
		for range 64 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if s.Consume(token, b) == nil {
					successes.Add(1)
				}
			}()
		}
		wg.Wait()
		if successes.Load() != 1 {
			t.Fatalf("successes = %d", successes.Load())
		}
	})
}

func TestTokens_Cap(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	current := now
	s := New(func() time.Time { return current }, rand.Reader)
	b := Binding{Issuer: "issuer"}
	first, err := s.Issue(b, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for range 511 {
		if _, err := s.Issue(b, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Issue(b, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.Consume(first, b), ErrInvalidToken) {
		t.Fatal("oldest token retained")
	}
	current = now.Add(5 * time.Minute)
	fresh, err := s.Issue(b, current.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Consume(fresh, b); err != nil {
		t.Fatal(err)
	}
}

func TestTokens_EvictExpiredBeforeLive(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	current := now
	s := New(func() time.Time { return current }, rand.Reader)
	b := Binding{Issuer: "issuer"}
	live, err := s.Issue(b, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for range 511 {
		if _, err := s.Issue(b, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	current = now.Add(time.Minute)
	if _, err := s.Issue(b, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.Consume(live, b); err != nil {
		t.Fatalf("live token evicted: %v", err)
	}
}

func TestTokens_RandomFailures(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	b := Binding{}
	s := New(func() time.Time { return now }, bytes.NewReader(make([]byte, 64)))
	token, err := s.Issue(b, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Issue(b, now.Add(time.Minute)); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, err := s.Issue(b, now.Add(time.Minute)); !errors.Is(err, io.EOF) {
		t.Fatalf("random error: %v", err)
	}
	if err := s.Consume(token, b); err != nil {
		t.Fatal(err)
	}
}

func TestTokens_BindingUsesExactBytes(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	s := New(func() time.Time { return now }, rand.Reader)
	b := Binding{Subject: string([]byte{0xff})}
	token, err := s.Issue(b, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.Consume(token, Binding{Subject: string([]byte{0xfe})}), ErrInvalidToken) {
		t.Fatal("different bytes accepted")
	}
	if err := s.Consume(token, b); err != nil {
		t.Fatal(err)
	}
}
