package admission

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestSession_RetryAfterPausesSuccessfulResponse(t *testing.T) {
	inWindow(t, func(t *testing.T) {
		s, dir, _ := freshSession(t)
		s.gate.hasMonotonic = func(time.Time) bool { return true }
		err := s.Do(context.Background(), allow, reserve, func(ctx context.Context) (Outcome, error) {
			if startErr := Start(ctx, func() error { return nil }); startErr != nil {
				return Outcome{}, startErr
			}
			return Outcome{Status: 200, RetryAfter: []RetryAfter{{Value: "30", ReceivedAt: time.Now()}}}, nil
		})
		status, statusErr := Inspect(dir)
		if !errors.Is(err, ErrPaused) || statusErr != nil || !status.Paused || status.RetryAfter.IsZero() {
			t.Fatalf("error=%v status=%+v status error=%v", err, status, statusErr)
		}
		if closeErr := s.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	})
}

func TestSession_AllRetryAfter(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second)
	date := base.Add(2 * time.Hour).Format(http.TimeFormat)
	makeValues := func(values ...string) []RetryAfter {
		fields := make([]RetryAfter, 0, len(values))
		for _, v := range values {
			fields = append(fields, RetryAfter{Value: v, ReceivedAt: base})
		}
		return fields
	}
	for _, tc := range []struct {
		name    string
		values  []RetryAfter
		want    time.Time
		invalid bool
	}{
		{"delta first", makeValues("60", date), base.Add(2 * time.Hour), false},
		{"date first", makeValues(date, "60"), base.Add(2 * time.Hour), false},
		{"malformed sibling", makeValues("bad", "60"), base.Add(time.Minute), true},
		{"empty sibling", makeValues("60", ""), base.Add(time.Minute), true},
		{"overflow and valid", makeValues("999999999999999999999999", "90"), base.Add(90 * time.Second), true},
		{"overflow only", makeValues("999999999999999999999999"), time.Time{}, true},
		{"elapsed", makeValues(base.Add(-time.Hour).Format(http.TimeFormat)), base.Add(-time.Hour), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dir, cfg := freshSession(t)
			err := s.record(Outcome{RetryAfter: tc.values})
			if (err != nil) != tc.invalid {
				t.Fatalf("record %v", err)
			}
			status, err := Inspect(dir)
			if err != nil || !status.Paused || !status.RetryAfter.Equal(tc.want) || status.RetryAfterReview != tc.invalid {
				t.Fatalf("status=%+v error=%v want=%v", status, err, tc.want)
			}
			if !errors.Is(s.gateError(), ErrPaused) {
				t.Fatal("gate did not pause")
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(dir, cfg)
			if err != nil {
				t.Fatal(err)
			}
			again, err := Inspect(dir)
			if err != nil || !again.Paused || !again.RetryAfter.Equal(tc.want) || again.RetryAfterReview != tc.invalid {
				t.Fatalf("reopen status=%+v error=%v", again, err)
			}
			if tc.invalid {
				if err = s.Resume(true); err != nil {
					t.Fatal(err)
				}
				status, err = Inspect(dir)
				if err != nil || status.RetryAfterReview || status.Paused || !status.RetryAfter.Equal(tc.want) {
					t.Fatalf("reconciled status=%+v error=%v", status, err)
				}
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("different receipt times", func(t *testing.T) {
		s, _, _ := freshSession(t)
		outcome := Outcome{RetryAfter: []RetryAfter{{Value: "120", ReceivedAt: base}, {Value: "90", ReceivedAt: base.Add(time.Minute)}}}
		if err := s.record(outcome); err != nil {
			t.Fatal(err)
		}
		if !s.state.RetryAfter.Equal(base.Add(150 * time.Second)) {
			t.Fatalf("deadline %v", s.state.RetryAfter)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	})
}
