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
	b := Binding{Issuer: "issuer", Audience: "audience", Subject: "subject", Email: "owner@example.com", Route: "/allowlist/revoke", TargetID: 42, Stage: StageForm}
	t.Run("single use and binding", func(t *testing.T) {
		s := New(clock, rand.Reader)
		token, err := s.Issue(b)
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
		if consumeErr := s.Consume(token, b); consumeErr != nil {
			t.Fatal(consumeErr)
		}
		if !errors.Is(s.Consume(token, b), ErrInvalidToken) {
			t.Fatal("replay accepted")
		}
	})
	t.Run("expiry", func(t *testing.T) {
		for _, tc := range []struct {
			elapsed time.Duration
			valid   bool
		}{{5*time.Minute - time.Nanosecond, true}, {5 * time.Minute, false}} {
			current := now
			s := New(func() time.Time { return current }, rand.Reader)
			token, err := s.Issue(b)
			if err != nil {
				t.Fatal(err)
			}
			current = now.Add(tc.elapsed)
			consumeErr := s.Consume(token, b)
			if tc.valid && consumeErr != nil {
				t.Fatal(consumeErr)
			}
			if !tc.valid && !errors.Is(consumeErr, ErrInvalidToken) {
				t.Fatal("expired token accepted")
			}
		}
	})
	t.Run("concurrent", func(t *testing.T) {
		s := New(clock, rand.Reader)
		token, err := s.Issue(b)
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
	b := Binding{Issuer: "issuer", Stage: StageForm}
	first, err := s.Issue(b)
	if err != nil {
		t.Fatal(err)
	}
	for range 511 {
		if _, issueErr := s.Issue(b); issueErr != nil {
			t.Fatal(issueErr)
		}
	}
	if _, issueErr := s.Issue(b); issueErr != nil {
		t.Fatal(issueErr)
	}
	if !errors.Is(s.Consume(first, b), ErrInvalidToken) {
		t.Fatal("oldest token retained")
	}
	current = now.Add(5 * time.Minute)
	fresh, err := s.Issue(b)
	if err != nil {
		t.Fatal(err)
	}
	if consumeErr := s.Consume(fresh, b); consumeErr != nil {
		t.Fatal(consumeErr)
	}
}

func TestTokens_EvictExpiredBeforeLive(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	current := now
	s := New(func() time.Time { return current }, rand.Reader)
	b := Binding{Issuer: "issuer", Stage: StageForm}
	for range 511 {
		if _, issueErr := s.Issue(b); issueErr != nil {
			t.Fatal(issueErr)
		}
	}
	current = now.Add(time.Minute)
	live, err := s.Issue(b)
	if err != nil {
		t.Fatal(err)
	}
	current = now.Add(5 * time.Minute)
	if _, issueErr := s.Issue(b); issueErr != nil {
		t.Fatal(issueErr)
	}
	if consumeErr := s.Consume(live, b); consumeErr != nil {
		t.Fatalf("live token evicted: %v", consumeErr)
	}

}

func TestTokens_RandomFailures(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	b := Binding{Stage: StageForm}
	s := New(func() time.Time { return now }, bytes.NewReader(make([]byte, 64)))
	token, err := s.Issue(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, issueErr := s.Issue(b); issueErr == nil {
		t.Fatal("duplicate accepted")
	}
	if _, issueErr := s.Issue(b); !errors.Is(issueErr, io.EOF) {
		t.Fatalf("random error: %v", issueErr)
	}
	if consumeErr := s.Consume(token, b); consumeErr != nil {
		t.Fatal(consumeErr)
	}
}

func TestTokens_BindingUsesExactBytes(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	s := New(func() time.Time { return now }, rand.Reader)
	b := Binding{Subject: string([]byte{0xff}), Stage: StageForm}
	token, err := s.Issue(b)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.Consume(token, Binding{Subject: string([]byte{0xfe}), Stage: StageForm}), ErrInvalidToken) {
		t.Fatal("different bytes accepted")
	}
	if consumeErr := s.Consume(token, b); consumeErr != nil {
		t.Fatal(consumeErr)
	}
}

func TestTokens_Stage(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ issued, attempted Stage }{{StageForm, StageConfirm}, {StageConfirm, StageForm}} {
		s := New(func() time.Time { return now }, rand.Reader)
		b := Binding{Stage: tc.issued}
		token, err := s.Issue(b)
		if err != nil {
			t.Fatal(err)
		}
		wrong := b
		wrong.Stage = tc.attempted
		if !errors.Is(s.Consume(token, wrong), ErrInvalidToken) {
			t.Fatal("wrong stage accepted")
		}
		if consumeErr := s.Consume(token, b); consumeErr != nil {
			t.Fatal(consumeErr)
		}
	}
	s := New(func() time.Time { return now }, rand.Reader)
	if _, err := s.Issue(Binding{}); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("invalid stage accepted")
	}
}
