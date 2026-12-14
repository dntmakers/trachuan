package fixture

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type failingFinishStore struct {
	*fakeLedger
	failure error
}

func (s failingFinishStore) Finish(ctx context.Context, id string, c ledger.Completion) error {
	_ = s.fakeLedger.Finish(ctx, id, c)
	return s.failure
}

type cancelFetcher struct {
	response transport.Response
	cancel   context.CancelFunc
}

func (f cancelFetcher) Fetch(context.Context, transport.Request) (transport.Response, error) {
	f.cancel()
	return f.response, context.Canceled
}

type joinedGate struct {
	*fakeGate
	failure error
}

func (g joinedGate) Do(ctx context.Context, p func(context.Context) error, r func(context.Context, time.Time) error, f func(context.Context) (admission.Outcome, error)) error {
	return errors.Join(g.fakeGate.Do(ctx, p, r, f), g.failure)
}

func TestCapture_Refusals(t *testing.T) {
	for _, cause := range []error{transport.ErrAddress, transport.ErrPeer, transport.ErrURL, transport.ErrProtocol, admission.ErrWriteDeadline, x509.UnknownAuthorityError{Cert: &x509.Certificate{}}} {
		for _, sent := range []bool{false, true} {
			t.Run(fmt.Sprintf("%T/sent-%t", cause, sent), func(t *testing.T) {
				cfg, fetch, store, gate, objects, manifest := configForTest()
				fetch.responses = []transport.Response{{Sent: sent}}
				fetch.errs = []error{errors.Join(cause, admission.ErrPaused)}
				_, repeat, stop, err := runAttempt(context.Background(), cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
				want := ledger.OutcomeRefused
				if sent {
					want = ledger.OutcomeFailure
				}
				var line struct{ Outcome string }
				if e := json.Unmarshal(manifest.Bytes(), &line); e != nil {
					t.Fatal(e)
				}
				if err != nil || repeat || stop != "refused" || line.Outcome != "refused" || len(store.completions) != 1 || store.completions[0].Outcome != want || !store.completions[0].Paused || gate.pauses == 0 || len(objects.bodies) != 0 {
					t.Fatalf("sent=%v repeat=%v stop=%s error=%v line=%+v ledger=%+v pauses=%d", sent, repeat, stop, err, line, store.completions, gate.pauses)
				}
			})
		}
	}
}

func TestCapture_CallerCancellation(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		response              transport.Response
		fetchErr, errorToJoin error
		wantStop, wantOutcome string
	}{
		{"cancel", transport.Response{Sent: true}, context.Canceled, nil, "cancelled", "interrupted"},
		{"denial and close", transport.Response{Sent: true, Status: 403}, admission.ErrWindowClosed, nil, "denied", "denied"},
		{"independent failure", transport.Response{Sent: true}, context.Canceled, errors.New("gate persistence"), "cancelled", "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg, fetch, store, gate, _, manifest := configForTest()
			fetch.responses = []transport.Response{tc.response}
			fetch.errs = []error{tc.fetchErr}
			if tc.errorToJoin != nil {
				cfg.Gate = joinedGate{fakeGate: gate, failure: tc.errorToJoin}
			}
			if errors.Is(tc.fetchErr, context.Canceled) {
				cfg.Fetcher = cancelFetcher{response: tc.response, cancel: cancel}
			}
			_, repeat, stop, err := runAttempt(ctx, cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
			var line struct{ Outcome string }
			if e := json.Unmarshal(manifest.Bytes(), &line); e != nil {
				t.Fatal(e)
			}
			if repeat || stop != tc.wantStop || line.Outcome != tc.wantOutcome || len(store.completions) != 1 {
				t.Fatalf("repeat=%v stop=%s error=%v line=%+v", repeat, stop, err, line)
			}
			if tc.errorToJoin != nil && !errors.Is(err, tc.errorToJoin) {
				t.Fatalf("lost independent error: %v", err)
			}
		})
	}
}

func TestCapture_PersistenceErrorPreservesOutcome(t *testing.T) {
	for _, denied := range []bool{false, true} {
		t.Run(fmt.Sprintf("denied-%t", denied), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg, fetch, store, gate, _, manifest := configForTest()
			failure := errors.New("ledger failure")
			cfg.Store = failingFinishStore{fakeLedger: store, failure: failure}
			stopWant := "cancelled"
			if denied {
				fetch.responses = []transport.Response{{Sent: true, Status: 403}}
				fetch.errs = []error{admission.ErrWindowClosed}
				stopWant = "denied"
			} else {
				cfg.Fetcher = cancelFetcher{response: transport.Response{Sent: true}, cancel: cancel}
			}
			_, repeat, stop, err := runAttempt(ctx, cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
			if repeat || stop != stopWant || manifest.Len() != 0 || gate.pauses == 0 || !errors.Is(err, failure) {
				t.Fatalf("repeat=%v stop=%s manifest=%q pauses=%d error=%v", repeat, stop, manifest.String(), gate.pauses, err)
			}
		})
	}
}

func TestCapture_RetryAfterStops(t *testing.T) {
	cfg, fetch, store, gate, objects, manifest := configForTest()
	cfg.Gate = joinedGate{fakeGate: gate, failure: admission.ErrPaused}
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("body"), RetryAfter: []admission.RetryAfter{{Value: "60", ReceivedAt: time.Now()}}}}
	_, repeat, stop, err := runAttempt(context.Background(), cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
	var line struct{ Outcome string }
	if e := json.Unmarshal(manifest.Bytes(), &line); e != nil {
		t.Fatal(e)
	}
	if err != nil || repeat || stop != "paused" || line.Outcome != "recorded" || len(objects.bodies) != 1 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeSuccess {
		t.Fatalf("repeat=%v stop=%s error=%v line=%+v ledger=%+v", repeat, stop, err, line, store.completions)
	}
}

func TestCapture_StatusBeforeBody(t *testing.T) {
	for _, status := range []int{302, 502} {
		got := decide(transport.Response{Sent: true, Status: status, Overrun: true}, context.Canceled, ledger.RouteAct)
		if got.outcome != "invalid_body" {
			t.Errorf("overrun status=%d outcome=%s", status, got.outcome)
		}
	}
	for _, tc := range []struct {
		status int
		err    error
		want   string
	}{
		{302, transport.ErrDecode, "redirect"}, {502, transport.ErrDecode, "failed"},
		{302, transport.ErrTransfer, "redirect"}, {502, transport.ErrTransfer, "failed"},
	} {
		got := decide(transport.Response{Sent: true, Status: tc.status, Body: []byte{0xff}}, tc.err, ledger.RouteAct)
		if got.outcome != tc.want {
			t.Errorf("status=%d got=%s want=%s", tc.status, got.outcome, tc.want)
		}
	}
}
