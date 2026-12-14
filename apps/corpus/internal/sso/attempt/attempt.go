package attempt

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

var ErrDuplicate = errors.New("duplicate attempt")

type Store interface {
	Reserve(context.Context, ledger.Reservation) (bool, error)
	Finish(context.Context, string, ledger.Completion) error
}

var _ Store = (*ledger.Ledger)(nil)

type Gate interface {
	Do(context.Context, func(context.Context) error, func(context.Context, time.Time) error, func(context.Context) (admission.Outcome, error)) error
	Pause() error
	Track() (func(), error)
}

var _ Gate = (*admission.Session)(nil)

type Observation struct {
	Sent                     bool
	Status                   int
	Challenge                bool
	Overrun                  bool
	InvalidBody              bool
	RetryAfter               []admission.RetryAfter
	VerifiedNotModified      bool
	WireBytes, ExpandedBytes int64
}

func IOInterrupted(err error) bool {
	if IsSafetyRefusal(err) {
		return false
	}
	return errors.Is(err, admission.ErrWindowClosed) || errors.Is(err, admission.ErrPaused) || errors.Is(err, context.Canceled) || (errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, admission.ErrAttemptTimeout))
}

func nilValue(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func Run(ctx context.Context, permission func(context.Context) error, store Store, gate Gate, reservation ledger.Reservation, transfer func(context.Context) (Observation, error)) error {
	return run(ctx, permission, store, gate, reservation, transfer, nil)
}

func RunWithPrepare(ctx context.Context, permission func(context.Context) error, store Store, gate Gate, reservation ledger.Reservation, transfer func(context.Context) (Observation, error), prepare func(context.Context) error) error {
	if prepare == nil {
		return errors.New("prepare is required")
	}
	return run(ctx, permission, store, gate, reservation, transfer, prepare)
}

func run(ctx context.Context, permission func(context.Context) error, store Store, gate Gate, reservation ledger.Reservation, transfer func(context.Context) (Observation, error), prepare func(context.Context) error) error {
	if permission == nil || nilValue(store) || nilValue(gate) || transfer == nil {
		return errors.New("permission, store, gate and transfer are required")
	}
	release, err := gate.Track()
	if err != nil {
		return fmt.Errorf("track attempt: %w", err)
	}
	if release == nil {
		return errors.New("track attempt: missing release")
	}
	defer release()
	var created bool
	var started time.Time
	var observation Observation
	var transferErr error
	var transferred bool
	var reserveErr error
	err = gate.Do(ctx, permission, func(ctx context.Context, at time.Time) error {
		reservation.StartedAt = at.UTC().Truncate(time.Microsecond)
		started = time.Now()
		created, reserveErr = store.Reserve(ctx, reservation)
		if reserveErr != nil {
			created = false
			return reserveErr
		}
		if !created {
			return ErrDuplicate
		}
		return nil
	}, func(ctx context.Context) (admission.Outcome, error) {
		observation, transferErr = transfer(ctx)
		transferred = true
		return admission.Outcome{Status: observation.Status, Challenge: observation.Challenge, RetryAfter: observation.RetryAfter}, transferErr
	})
	denied := observation.Status == 401 || observation.Status == 403 || observation.Status == 429 || observation.Challenge
	completeResponse := transferred && transferErr == nil && observation.Sent && observation.Status >= 200 && observation.Status <= 599
	paused := denied || len(observation.RetryAfter) > 0 || errors.Is(transferErr, admission.ErrPaused) || (!completeResponse && errors.Is(err, admission.ErrPaused))
	if transferErr != nil && !errors.Is(err, transferErr) {
		err = errors.Join(err, transferErr)
	}
	if paused && !errors.Is(err, sourcegate.ErrSourcePaused) {
		err = errors.Join(sourcegate.ErrSourcePaused, err)
	}
	if reserveErr != nil && !errors.Is(reserveErr, ledger.ErrFence) && !errors.Is(reserveErr, ledger.ErrBudget) {
		return errors.Join(sourcegate.ErrSourcePaused, err, gate.Pause())
	}
	if !created {
		if err == nil {
			return errors.New("gate returned without a reservation")
		}
		return err
	}
	var prepareErr error
	if prepare != nil && completeResponse && !denied && !observation.Overrun && !observation.InvalidBody {
		prepareCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		prepareErr = prepare(prepareCtx)
		cancel()
		if prepareErr != nil {
			paused = true
			err = errors.Join(sourcegate.ErrSourcePaused, err, fmt.Errorf("prepare: %w", prepareErr), gate.Pause())
		}
	}
	if !observation.Sent && observation.Status != 0 {
		err = errors.Join(err, errors.New("status reported without a send"))
	}
	if err == nil && !observation.Sent {
		err = errors.New("transfer did not send")
	}
	validNotModified := observation.Status == 304 && reservation.Purpose == ledger.PurposeConditional && observation.VerifiedNotModified && observation.WireBytes == 0 && observation.ExpandedBytes == 0
	if err == nil && observation.Status != 200 && !validNotModified {
		err = fmt.Errorf("unsuccessful status: %d", observation.Status)
	}
	overrun := observation.Overrun
	refused := IsSafetyRefusal(transferErr)
	if overrun || refused || observation.InvalidBody {
		paused = true
		pauseErr := gate.Pause()
		if overrun {
			err = errors.Join(err, ledger.ErrBudget)
		}
		err = errors.Join(sourcegate.ErrSourcePaused, err, pauseErr)
	}
	interruption := err
	if transferred {
		interruption = transferErr
	}
	completion := ledger.Completion{Sent: observation.Sent, WireBytes: observation.WireBytes, ExpandedBytes: observation.ExpandedBytes, Elapsed: time.Since(started), Paused: paused, Overrun: overrun}
	if observation.Sent && observation.Status >= 100 && observation.Status <= 599 {
		status := int32(observation.Status)
		completion.Status = &status
	}
	switch {
	case denied:
		completion.Outcome = ledger.OutcomeDenied
	case overrun:
		completion.Outcome = ledger.OutcomeFailure
	case refused && observation.Sent:
		completion.Outcome = ledger.OutcomeFailure
	case (observation.InvalidBody || prepareErr != nil) && observation.Sent:
		completion.Outcome = ledger.OutcomeFailure
	case !observation.Sent:
		completion.Outcome = ledger.OutcomeRefused
	case completeResponse && (observation.Status == 200 || validNotModified):
		completion.Outcome = ledger.OutcomeSuccess
	case completeResponse:
		completion.Outcome = ledger.OutcomeFailure
	case IOInterrupted(interruption):
		completion.Outcome = ledger.OutcomeInterrupted
	case err != nil:
		completion.Outcome = ledger.OutcomeFailure
	default:
		completion.Outcome = ledger.OutcomeSuccess
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	finishErr := store.Finish(finishCtx, reservation.ID, completion)
	cancel()
	if finishErr != nil {
		if overrun {
			return errors.Join(err, fmt.Errorf("finish attempt: %w", finishErr))
		}
		return errors.Join(sourcegate.ErrSourcePaused, err, fmt.Errorf("finish attempt: %w", finishErr), gate.Pause())
	}
	return errors.Join(err, ctx.Err())
}
