package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type causeAfterResponseGate struct {
	*fakeGate
	cancel             context.CancelCauseFunc
	cause, independent error
}

func (g causeAfterResponseGate) Do(ctx context.Context, p func(context.Context) error, r func(context.Context, time.Time) error, f func(context.Context) (admission.Outcome, error)) error {
	err := g.fakeGate.Do(ctx, p, r, f)
	g.cancel(g.cause)
	return errors.Join(err, ctx.Err(), context.Cause(ctx), g.independent)
}

func TestCapture_PolicyCustomCauseAfterResponse(t *testing.T) {
	for _, independent := range []bool{false, true} {
		t.Run(fmt.Sprintf("independent-%t", independent), func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			cause, failure := errors.New("caller stopped"), errors.New("independent failure")
			cfg, fetch, store, gate, _, manifest := configForTest()
			g := causeAfterResponseGate{fakeGate: gate, cancel: cancel, cause: cause}
			if independent {
				g.independent = failure
			}
			cfg.Gate = g
			fetch.responses = []transport.Response{{Sent: true, Status: 404, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("missing")}}
			_, _, stop, err := runAttempt(ctx, cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
			var line manifestLine
			if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if (err != nil) != independent || independent && !errors.Is(err, failure) || stop != "cancelled" || line.Outcome != "missing" || len(line.PauseReasons) != 0 || gate.pauses != 0 || len(store.completions) != 1 || store.completions[0].Paused {
				t.Fatalf("line %+v stop %s error %v completions %+v", line, stop, err, store.completions)
			}
		})
	}
}

type cancelAfterResponseGate struct {
	*fakeGate
	cancel context.CancelFunc
}

func (g cancelAfterResponseGate) Do(ctx context.Context, p func(context.Context) error, r func(context.Context, time.Time) error, f func(context.Context) (admission.Outcome, error)) error {
	err := g.fakeGate.Do(ctx, p, r, f)
	g.cancel()
	return errors.Join(err, context.Canceled)
}

func TestCapture_PolicyCancellationAfterResponse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg, fetch, store, gate, _, manifest := configForTest()
	cfg.Gate = cancelAfterResponseGate{fakeGate: gate, cancel: cancel}
	fetch.responses = []transport.Response{{Sent: true, Status: 404, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("missing")}}
	_, _, stop, err := runAttempt(ctx, cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || stop != "cancelled" || line.Outcome != "missing" || len(line.PauseReasons) != 0 || gate.pauses != 0 || len(store.completions) != 1 || store.completions[0].Paused || store.completions[0].Outcome != ledger.OutcomeFailure {
		t.Fatalf("line %+v stop %s error %v completions %+v", line, stop, err, store.completions)
	}
}

func TestCapture_PolicyPauseAfterResponse(t *testing.T) {
	cfg, fetch, store, gate, _, manifest := configForTest()
	cfg.Gate = joinedGate{fakeGate: gate, failure: admission.ErrPaused}
	fetch.responses = []transport.Response{{Sent: true, Status: 404, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("missing")}}
	_, _, stop, err := runAttempt(context.Background(), cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || stop != "paused" || line.Outcome != "missing" || len(line.PauseReasons) != 0 || gate.pauses != 0 || len(store.completions) != 1 || store.completions[0].Paused {
		t.Fatalf("line %+v stop %s error %v completions %+v", line, stop, err, store.completions)
	}
}

func TestCapture_PolicyDeadlineAfterResponse(t *testing.T) {
	cfg, fetch, store, gate, _, manifest := configForTest()
	cfg.Gate = joinedGate{fakeGate: gate, failure: context.DeadlineExceeded}
	fetch.responses = []transport.Response{{Sent: true, Status: 404, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("missing")}}
	_, _, stop, err := runAttempt(context.Background(), cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || stop != "cancelled" || line.Outcome != "missing" || len(line.PauseReasons) != 0 || gate.pauses != 0 || len(store.completions) != 1 || store.completions[0].Paused {
		t.Fatalf("line %+v stop %s error %v completions %+v", line, stop, err, store.completions)
	}
}

func TestCapture_PolicyWindowAfterResponse(t *testing.T) {
	cfg, fetch, store, gate, _, manifest := configForTest()
	cfg.Gate = joinedGate{fakeGate: gate, failure: admission.ErrWindowClosed}
	fetch.responses = []transport.Response{{Sent: true, Status: 404, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("missing")}}
	_, _, stop, err := runAttempt(context.Background(), cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || stop != "window_closed" || line.Outcome != "missing" || len(line.PauseReasons) != 0 || gate.pauses != 0 || len(store.completions) != 1 || store.completions[0].Paused {
		t.Fatalf("line %+v stop %s error %v completions %+v", line, stop, err, store.completions)
	}
}

func TestCapture_CanceledTransfer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cause  error
		stop   string
		paused bool
	}{
		{"caller", context.Canceled, "cancelled", false},
		{"deadline", context.DeadlineExceeded, "cancelled", false},
		{"shared", errors.Join(context.Canceled, admission.ErrPaused), "paused", true},
		{"window", errors.Join(context.Canceled, admission.ErrWindowClosed), "window_closed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, _, _, manifest := configForTest()
			fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}}}
			fetch.errs = []error{errors.Join(transport.ErrTransfer, tc.cause)}
			_, repeat, stop, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
			var line manifestLine
			if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if err != nil || repeat || stop != tc.stop || line.Outcome != "interrupted" || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeInterrupted || store.completions[0].Paused != tc.paused {
				t.Fatalf("line %+v stop %s error %v completions %+v", line, stop, err, store.completions)
			}
		})
	}
}

func TestCapture_InternalTimeoutIsTransient(t *testing.T) {
	cfg, fetch, store, gate, _, manifest := configForTest()
	cfg.Gate = joinedGate{fakeGate: gate, failure: admission.ErrAttemptTimeout}
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}}}
	fetch.errs = []error{errors.Join(transport.ErrTransfer, context.DeadlineExceeded, admission.ErrAttemptTimeout)}
	_, repeat, stop, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || !repeat || stop != "" || line.Outcome != "failed" || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeFailure || store.completions[0].Paused {
		t.Fatalf("line %+v stop %s error %v completions %+v", line, stop, err, store.completions)
	}
}

func TestCapture_InternalTimeoutPreservesIndependentError(t *testing.T) {
	cfg, fetch, _, gate, _, _ := configForTest()
	failure := errors.New("independent failure")
	cfg.Gate = joinedGate{fakeGate: gate, failure: errors.Join(admission.ErrAttemptTimeout, failure)}
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}}}
	fetch.errs = []error{errors.Join(transport.ErrTransfer, context.DeadlineExceeded, admission.ErrAttemptTimeout)}
	_, repeat, _, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
	if repeat || !errors.Is(err, failure) {
		t.Fatalf("repeat %v error %v", repeat, err)
	}
}

type cancelFinishStore struct {
	*fakeLedger
	cancel context.CancelFunc
}

func (s cancelFinishStore) Finish(ctx context.Context, id string, c ledger.Completion) error {
	if err := s.fakeLedger.Finish(ctx, id, c); err != nil {
		return err
	}
	s.cancel()
	return nil
}

func TestCapture_CompleteRedirectWithRetryAfter(t *testing.T) {
	cfg, fetch, store, gate, _, manifest := configForTest()
	cfg.Gate = joinedGate{fakeGate: gate, failure: admission.ErrPaused}
	skipToAct(&cfg)
	fetch.responses = []transport.Response{{Sent: true, Status: 302, RetryAfter: []admission.RetryAfter{{Value: "60", ReceivedAt: time.Now()}}}, {Sent: true, Status: 200}}
	result, err := Capture(context.Background(), cfg)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || result.Stopped != "paused" || fetch.calls != 1 || line.Outcome != "redirect" || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeFailure || !store.completions[0].Paused {
		t.Fatalf("outcome %s result %+v err %v completions %+v", line.Outcome, result, err, store.completions)
	}
}

func TestCapture_CancelDuringFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg, fetch, store, _, objects, manifest := configForTest()
	skipToAct(&cfg)
	cfg.Store = cancelFinishStore{fakeLedger: store, cancel: cancel}
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("valid")}, {Sent: true, Status: 403}}
	result, err := Capture(ctx, cfg)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || result.Stopped != "cancelled" || fetch.calls != 1 || line.Outcome != "recorded" || line.MediaType != "text/plain" || line.PauseReasons == nil || len(line.PauseReasons) != 0 || len(objects.bodies) != 1 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeSuccess {
		t.Fatalf("result %+v outcome %s error %v calls %d", result, line.Outcome, err, fetch.calls)
	}
}
