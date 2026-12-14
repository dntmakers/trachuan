package attempt

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

type fakeStore struct {
	created               bool
	reserveErr, finishErr error
	reservation           ledger.Reservation
	completion            ledger.Completion
	finishes              int
	finishContextErr      error
}

func (s *fakeStore) Reserve(_ context.Context, r ledger.Reservation) (bool, error) {
	s.reservation = r
	return s.created, s.reserveErr
}
func (s *fakeStore) Finish(ctx context.Context, _ string, c ledger.Completion) error {
	s.finishes++
	s.completion = c
	s.finishContextErr = ctx.Err()
	return s.finishErr
}

type fakeGate struct {
	before, after, trackErr error
	now                     time.Time
	outcome                 *admission.Outcome
	pause                   func() error
	release                 func()
}

func (g fakeGate) Pause() error {
	if g.pause != nil {
		return g.pause()
	}
	return nil
}
func (g fakeGate) Track() (func(), error) {
	if g.trackErr != nil {
		return nil, g.trackErr
	}
	if g.release != nil {
		return g.release, nil
	}
	return func() {}, nil
}

func (g fakeGate) Do(ctx context.Context, permission func(context.Context) error, reserve func(context.Context, time.Time) error, transfer func(context.Context) (admission.Outcome, error)) error {
	if g.before != nil {
		return g.before
	}
	if err := permission(ctx); err != nil {
		return err
	}
	if err := reserve(ctx, g.now); err != nil {
		return err
	}
	if g.after != nil {
		return g.after
	}
	o, err := transfer(ctx)
	if g.outcome != nil {
		*g.outcome = o
	}
	if o.Status == 403 || o.Challenge {
		return admission.ErrPaused
	}
	return err
}
func TestRun_Accounting(t *testing.T) {
	failure := errors.New("transfer failure")
	cases := []struct {
		name                             string
		created                          bool
		reserveErr, gateErr, transferErr error
		obs                              Observation
		want                             ledger.Outcome
		wantErr                          error
		finishes, transfers              int
	}{
		{name: "duplicate", wantErr: ErrDuplicate},
		{name: "reserve error", reserveErr: failure, wantErr: failure},
		{name: "paused before send", created: true, gateErr: admission.ErrPaused, want: ledger.OutcomeRefused, wantErr: sourcegate.ErrSourcePaused, finishes: 1},
		{name: "close before send", created: true, gateErr: admission.ErrWindowClosed, want: ledger.OutcomeRefused, wantErr: admission.ErrWindowClosed, finishes: 1},
		{name: "success", created: true, obs: Observation{Sent: true, Status: 200, WireBytes: 3, ExpandedBytes: 4}, want: ledger.OutcomeSuccess, finishes: 1, transfers: 1},
		{name: "partial cancelled", created: true, obs: Observation{Sent: true, WireBytes: 3}, transferErr: context.Canceled, want: ledger.OutcomeInterrupted, wantErr: context.Canceled, finishes: 1, transfers: 1},
		{name: "failure", created: true, obs: Observation{Sent: true}, transferErr: failure, want: ledger.OutcomeFailure, wantErr: failure, finishes: 1, transfers: 1},
		{name: "denial", created: true, obs: Observation{Sent: true, Status: 403, RetryAfter: []admission.RetryAfter{{Value: "120", ReceivedAt: time.Now()}}}, transferErr: admission.ErrWindowClosed, want: ledger.OutcomeDenied, wantErr: sourcegate.ErrSourcePaused, finishes: 1, transfers: 1},
		{name: "challenge", created: true, obs: Observation{Sent: true, Status: 200, Challenge: true}, want: ledger.OutcomeDenied, wantErr: sourcegate.ErrSourcePaused, finishes: 1, transfers: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeStore{created: tc.created, reserveErr: tc.reserveErr}
			calls := 0
			var outcome admission.Outcome
			err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Date(2026, 1, 1, 0, 0, 0, 123456789, time.FixedZone("x", 3600)), after: tc.gateErr, outcome: &outcome}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { calls++; return tc.obs, tc.transferErr })
			if !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && err != nil) {
				t.Fatalf("error %v, want %v", err, tc.wantErr)
			}
			if tc.transferErr != nil && !errors.Is(err, tc.transferErr) {
				t.Fatalf("transfer error %v missing from %v", tc.transferErr, err)
			}
			if calls > 0 && (outcome.Status != tc.obs.Status || outcome.Challenge != tc.obs.Challenge || !reflect.DeepEqual(outcome.RetryAfter, tc.obs.RetryAfter)) {
				t.Fatalf("gate outcome %+v", outcome)
			}
			if calls != tc.transfers || s.finishes != tc.finishes {
				t.Fatalf("calls %d finishes %d", calls, s.finishes)
			}
			if tc.finishes > 0 && (s.completion.Outcome != tc.want || s.completion.Sent != tc.obs.Sent || s.completion.WireBytes != tc.obs.WireBytes || s.completion.ExpandedBytes != tc.obs.ExpandedBytes || s.completion.Paused != (tc.want == ledger.OutcomeDenied || errors.Is(tc.gateErr, admission.ErrPaused)) || (tc.obs.Status == 0) != (s.completion.Status == nil) || (s.completion.Status != nil && *s.completion.Status != int32(tc.obs.Status))) {
				t.Fatalf("completion %+v", s.completion)
			}
			if s.reservation.StartedAt.Location() != time.UTC || s.reservation.StartedAt.Nanosecond()%1000 != 0 {
				t.Fatalf("timestamp %v", s.reservation.StartedAt)
			}
		})
	}
}
func TestRun_RetryAfterValues(t *testing.T) {
	base := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	values := []admission.RetryAfter{{Value: "60", ReceivedAt: base}, {Value: "", ReceivedAt: base.Add(time.Second)}, {Value: "120", ReceivedAt: base.Add(2 * time.Second)}}
	var outcome admission.Outcome
	store := &fakeStore{created: true}
	err := Run(context.Background(), func(context.Context) error { return nil }, store, fakeGate{now: base, outcome: &outcome}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) {
		return Observation{Sent: true, Status: 200, RetryAfter: values}, nil
	})
	if !errors.Is(err, sourcegate.ErrSourcePaused) || !store.completion.Paused || !reflect.DeepEqual(outcome.RetryAfter, values) {
		t.Fatalf("outcome %+v error %v", outcome, err)
	}
}

func TestRun_AttemptTimeoutIsTransient(t *testing.T) {
	store := &fakeStore{created: true}
	err := Run(context.Background(), func(context.Context) error { return nil }, store, fakeGate{now: time.Now()}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) {
		return Observation{Sent: true}, errors.Join(context.DeadlineExceeded, admission.ErrAttemptTimeout)
	})
	if !errors.Is(err, context.DeadlineExceeded) || store.completion.Outcome != ledger.OutcomeFailure {
		t.Fatalf("error %v completion %+v", err, store.completion)
	}
}

func TestRun_TrackFailure(t *testing.T) {
	failure := errors.New("track")
	s := &fakeStore{created: true}
	err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{trackErr: failure}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { t.Fatal("unexpected transfer"); return Observation{}, nil })
	if !errors.Is(err, failure) || s.finishes != 0 || !s.reservation.StartedAt.IsZero() {
		t.Fatalf("error %v store %+v", err, s)
	}
}

func TestRun_StatusAndDrain(t *testing.T) {
	for _, tc := range []struct {
		status   int
		verified bool
		want     ledger.Outcome
	}{
		{0, false, ledger.OutcomeFailure}, {199, false, ledger.OutcomeFailure},
		{200, false, ledger.OutcomeSuccess}, {301, false, ledger.OutcomeFailure},
		{206, false, ledger.OutcomeFailure}, {201, false, ledger.OutcomeFailure},
		{304, false, ledger.OutcomeFailure}, {304, true, ledger.OutcomeFailure},
		{404, false, ledger.OutcomeFailure}, {500, false, ledger.OutcomeFailure},
	} {
		s := &fakeStore{created: true}
		released := false
		gate := fakeGate{now: time.Now(), release: func() {
			if s.finishes != 1 {
				t.Error("release before finish")
			}
			released = true
		}}
		err := Run(context.Background(), func(context.Context) error { return nil }, s, gate, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) {
			return Observation{Sent: true, Status: tc.status, VerifiedNotModified: tc.verified}, nil
		})
		if s.completion.Outcome != tc.want || (err == nil) != (tc.want == ledger.OutcomeSuccess) || !released || (tc.status == 0) != (s.completion.Status == nil) || (s.completion.Status != nil && *s.completion.Status != int32(tc.status)) {
			t.Errorf("status %d verified %v: outcome %s err %v released %v", tc.status, tc.verified, s.completion.Outcome, err, released)
		}
	}
}

func TestRun_PausedSiblingIsInterrupted(t *testing.T) {
	s := &fakeStore{created: true}
	err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now()}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { return Observation{Sent: true}, admission.ErrPaused })
	if !errors.Is(err, sourcegate.ErrSourcePaused) || s.completion.Outcome != ledger.OutcomeInterrupted || !s.completion.Paused {
		t.Fatalf("error %v completion %+v", err, s.completion)
	}
}

func TestRun_ConditionalNotModified(t *testing.T) {
	for _, tc := range []struct {
		purpose        ledger.Purpose
		verified       bool
		wire, expanded int64
		success        bool
	}{
		{ledger.PurposeConditional, true, 0, 0, true},
		{ledger.PurposeConditional, false, 0, 0, false},
		{ledger.PurposeBody, true, 0, 0, false},
		{ledger.PurposeConditional, true, 1, 0, false},
		{ledger.PurposeConditional, true, 0, 1, false},
	} {
		s := &fakeStore{created: true}
		err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now()}, ledger.Reservation{ID: "a", MaxBytes: 100, Purpose: tc.purpose}, func(context.Context) (Observation, error) {
			return Observation{Sent: true, Status: 304, VerifiedNotModified: tc.verified, WireBytes: tc.wire, ExpandedBytes: tc.expanded}, nil
		})
		if (err == nil) != tc.success || (s.completion.Outcome == ledger.OutcomeSuccess) != tc.success || s.completion.Status == nil || *s.completion.Status != 304 {
			t.Errorf("case %+v: err %v completion %+v", tc, err, s.completion)
		}
	}
}

func TestRun_PersistenceFailureSignalsPause(t *testing.T) {
	failure := errors.New("ledger error")
	for _, finish := range []bool{false, true} {
		s := &fakeStore{created: true}
		if finish {
			s.finishErr = failure
		} else {
			s.reserveErr = failure
		}
		paused := 0
		err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now(), pause: func() error { paused++; return nil }}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) {
			return Observation{Sent: true, Status: 200}, admission.ErrWindowClosed
		})
		if !errors.Is(err, sourcegate.ErrSourcePaused) || !errors.Is(err, failure) || paused != 1 || (finish && !errors.Is(err, admission.ErrWindowClosed)) {
			t.Errorf("finish %v err %v paused %d", finish, err, paused)
		}
	}
}

func TestRun_ExpectedReservationRefusal(t *testing.T) {
	for _, failure := range []error{ledger.ErrFence, ledger.ErrBudget, nil} {
		want := failure
		if want == nil {
			want = ErrDuplicate
		}
		s := &fakeStore{reserveErr: failure}
		pauses := 0
		err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now(), pause: func() error { pauses++; return nil }}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { t.Fatal("unexpected transfer"); return Observation{}, nil })
		if !errors.Is(err, want) || errors.Is(err, sourcegate.ErrSourcePaused) || pauses != 0 || s.finishes != 0 {
			t.Errorf("error %v pauses %d finishes %d", err, pauses, s.finishes)
		}
	}
}

func TestRun_ExpectedErrorsAndIndependentPause(t *testing.T) {
	for _, finish := range []bool{false, true} {
		for _, failure := range []error{ledger.ErrFence, ledger.ErrBudget} {
			s := &fakeStore{created: true}
			if finish {
				s.finishErr = failure
			} else {
				s.reserveErr = errors.Join(failure, admission.ErrPaused)
			}
			pauses := 0
			err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now(), pause: func() error { pauses++; return nil }}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { return Observation{Sent: true, Status: 200}, nil })
			if !errors.Is(err, failure) || !errors.Is(err, sourcegate.ErrSourcePaused) || (pauses == 1) != finish {
				t.Errorf("finish %v error %v pauses %d", finish, err, pauses)
			}
		}
	}
}

func TestRun_TransferDuplicateStillFinishes(t *testing.T) {
	s := &fakeStore{created: true}
	err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now()}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { return Observation{Sent: true, Status: 200}, ErrDuplicate })
	if !errors.Is(err, ErrDuplicate) || s.finishes != 1 || s.completion.Outcome != ledger.OutcomeFailure {
		t.Fatalf("error %v finishes %d completion %+v", err, s.finishes, s.completion)
	}
}

func TestRun_InvalidStatus(t *testing.T) {
	for _, tc := range []struct {
		sent   bool
		status int
	}{{true, -1}, {true, 99}, {true, 600}, {true, math.MaxInt}, {false, 200}, {false, 403}} {
		s := &fakeStore{created: true}
		err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now()}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { return Observation{Sent: tc.sent, Status: tc.status}, nil })
		if err == nil || s.completion.Status != nil || s.completion.Outcome == ledger.OutcomeSuccess {
			t.Errorf("case %+v err %v completion %+v", tc, err, s.completion)
		}
		if tc.status == 403 && !errors.Is(err, sourcegate.ErrSourcePaused) {
			t.Errorf("denial lost: %v", err)
		}
	}
}

func TestRun_OverrunPausesAndPreservesCounts(t *testing.T) {
	for _, tc := range []struct {
		wire, expanded int64
		status         int
		transferErr    error
		want           ledger.Outcome
	}{
		{60, 50, 200, nil, ledger.OutcomeFailure}, {math.MaxInt64, 1, 200, nil, ledger.OutcomeFailure}, {60, 50, 403, nil, ledger.OutcomeDenied}, {60, 50, 200, context.Canceled, ledger.OutcomeFailure},
	} {
		s := &fakeStore{created: true}
		pauses := 0
		err := Run(context.Background(), func(context.Context) error { return nil }, s, fakeGate{now: time.Now(), pause: func() error { pauses++; return nil }}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) {
			return Observation{Sent: true, Status: tc.status, WireBytes: tc.wire, ExpandedBytes: tc.expanded, Overrun: true}, tc.transferErr
		})
		if !errors.Is(err, ledger.ErrBudget) || !errors.Is(err, sourcegate.ErrSourcePaused) || pauses != 1 || s.finishes != 1 || !s.completion.Paused || s.completion.Outcome != tc.want || s.completion.WireBytes != tc.wire || s.completion.ExpandedBytes != tc.expanded || (tc.transferErr != nil && !errors.Is(err, tc.transferErr)) {
			t.Errorf("case %+v err %v pauses %d completion %+v", tc, err, pauses, s.completion)
		}
	}
}

func TestRun_TransferErrorNotDuplicated(t *testing.T) {
	failure := errors.New("unique-transfer-error")
	err := Run(context.Background(), func(context.Context) error { return nil }, &fakeStore{created: true}, fakeGate{now: time.Now()}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { return Observation{Sent: true}, failure })
	if !errors.Is(err, failure) || strings.Count(err.Error(), failure.Error()) != 1 {
		t.Fatalf("error %v", err)
	}
}

func TestRun_FinishFailureStopsGate(t *testing.T) {
	failure := errors.New("finish")
	stopFailure := errors.New("stop")
	s := &fakeStore{created: true, finishErr: failure}
	stopped := 0
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Run(ctx, func(context.Context) error { return nil }, s, fakeGate{now: time.Now(), pause: func() error { stopped++; return stopFailure }}, ledger.Reservation{ID: "a", MaxBytes: 100}, func(context.Context) (Observation, error) { return Observation{Sent: true}, context.Canceled })
	if !errors.Is(err, failure) || !errors.Is(err, stopFailure) || !errors.Is(err, context.Canceled) || stopped != 1 || s.finishContextErr != nil {
		t.Fatalf("error %v stopped %d finish context %v", err, stopped, s.finishContextErr)
	}
}
