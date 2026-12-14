package attempt

import (
	"context"
	"errors"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

type afterTransferGate struct {
	fakeGate
	afterTransfer func()
	result        error
}

func (g afterTransferGate) Do(ctx context.Context, p func(context.Context) error, r func(context.Context, time.Time) error, f func(context.Context) (admission.Outcome, error)) error {
	err := g.fakeGate.Do(ctx, p, r, f)
	if g.afterTransfer != nil {
		g.afterTransfer()
	}
	return errors.Join(err, g.result)
}

func TestRun_IncompleteResponseBeforePause(t *testing.T) {
	gate := afterTransferGate{fakeGate: fakeGate{now: time.Now()}, result: admission.ErrPaused}
	store := &fakeStore{created: true}
	transferErr := errors.New("truncated response")
	_ = Run(context.Background(), func(context.Context) error { return nil }, store, gate, ledger.Reservation{ID: "test", MaxBytes: 100}, func(context.Context) (Observation, error) {
		return Observation{Sent: true, Status: 302}, transferErr
	})
	if store.finishes != 1 || store.completion.Outcome != ledger.OutcomeFailure || !store.completion.Paused {
		t.Fatalf("completion %+v", store.completion)
	}
}

func TestRun_CompleteResponseBeforeStop(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		stop   error
		cancel bool
		want   ledger.Outcome
	}{
		{"redirect-retry-after", 302, admission.ErrPaused, false, ledger.OutcomeFailure},
		{"success-retry-after", 200, admission.ErrPaused, false, ledger.OutcomeSuccess},
		{"success-late-cancel", 200, nil, true, ledger.OutcomeSuccess},
		{"missing-retry-after", 404, admission.ErrPaused, false, ledger.OutcomeFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			gate := afterTransferGate{fakeGate: fakeGate{now: time.Now()}, result: tc.stop}
			if tc.cancel {
				gate.afterTransfer = cancel
			}
			store := &fakeStore{created: true}
			prepared := 0
			err := RunWithPrepare(ctx, func(context.Context) error { return nil }, store, gate, ledger.Reservation{ID: "test", MaxBytes: 100}, func(context.Context) (Observation, error) {
				observation := Observation{Sent: true, Status: tc.status}
				if tc.stop != nil {
					observation.RetryAfter = []admission.RetryAfter{{Value: "60", ReceivedAt: time.Now()}}
				}
				return observation, nil
			}, func(context.Context) error { prepared++; return nil })
			if store.finishes != 1 || store.completion.Outcome != tc.want || prepared != 1 {
				t.Fatalf("completion %+v prepared %d error %v", store.completion, prepared, err)
			}
			if tc.stop != nil && (!errors.Is(err, tc.stop) || !store.completion.Paused) {
				t.Fatalf("stop %v completion %+v", err, store.completion)
			}
		})
	}
}
