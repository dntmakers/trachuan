package fixture

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type resumeLedger struct {
	ids          map[string]bool
	reservations []ledger.Reservation
}

func (s *resumeLedger) Reserve(_ context.Context, r ledger.Reservation) (bool, error) {
	if s.ids[r.ID] {
		return false, nil
	}
	if len(s.ids) >= 30 {
		return false, ledger.ErrBudget
	}
	s.ids[r.ID] = true
	s.reservations = append(s.reservations, r)
	return true, nil
}
func (s *resumeLedger) Finish(context.Context, string, ledger.Completion) error { return nil }
func TestCapture_ResumeAttempts(t *testing.T) {
	store := &resumeLedger{ids: map[string]bool{}}
	cfg, fetch, _, _, _, manifest := configForTest()
	cfg.Store = store
	ok := transport.Response{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("ok")}
	robots := transport.Response{Sent: true, Status: 404, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("not found")}
	terms := transport.Response{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/html"}}, Body: []byte("Singapore Statutes Online")}
	fetch.responses = []transport.Response{robots, ok, {Sent: true}}
	fetch.errs = []error{nil, nil, context.Canceled}
	first, err := Capture(context.Background(), cfg)
	if err != nil || first.Stopped != "cancelled" || first.Attempts != 3 {
		t.Fatalf("first %+v err %v", first, err)
	}
	progress, err := ReadManifest(bytes.NewReader(manifest.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !progress[1].Done || !progress[2].Done || progress[3].Done || progress[3].Attempts != 1 {
		t.Fatalf("progress %+v", progress)
	}
	cfg.Resume = true
	cfg.Recorded = progress
	fetch.calls = 0
	fetch.errs = nil
	fetch.responses = []transport.Response{terms, {Sent: true, Status: 403}}
	second, err := Capture(context.Background(), cfg)
	if err != nil || second.Recorded != 1 || second.Stopped != "denied" {
		t.Fatalf("second %+v err %v", second, err)
	}
	if len(store.reservations) < 4 || store.reservations[3].ID != "test-f03-r1" {
		t.Fatalf("reservations %+v", store.reservations)
	}
}
func TestCapture_ResumeDuplicateAndExhausted(t *testing.T) {
	for _, n := range []int{1, 2} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			cfg, fetch, _, _, _, _ := configForTest()
			cfg.Resume = true
			store := &resumeLedger{ids: map[string]bool{"test-f01-r0": true}}
			if n == 2 {
				store.ids["test-f01-r1"] = true
			}
			cfg.Store = store
			fetch.responses = []transport.Response{{Sent: true, Status: 403}}
			result, err := Capture(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if n == 1 && (len(store.reservations) != 1 || store.reservations[0].ID != "test-f01-r1") {
				t.Fatalf("reservations %+v", store.reservations)
			}
			if n == 2 && (result.Skipped != 1 || len(store.reservations) != 1 || store.reservations[0].ID != "test-f02-r0") {
				t.Fatalf("result %+v reservations %+v", result, store.reservations)
			}
		})
	}
}
func TestCapture_ResumeBudget(t *testing.T) {
	cfg, fetch, _, _, _, manifest := configForTest()
	store := &resumeLedger{ids: map[string]bool{}}
	cfg.Store = store
	ok := transport.Response{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("ok")}
	for i := 0; i < 14; i++ {
		response := ok
		if i == 0 {
			response = policyResponse(404, "text/plain", "not found")
		}
		if i == 2 || i == 3 {
			response = policyResponse(200, "text/html", "Singapore Statutes Online")
		}
		fetch.responses = append(fetch.responses, response)
		fetch.errs = append(fetch.errs, nil)
	}
	fetch.responses = append(fetch.responses, transport.Response{Sent: true})
	fetch.errs = append(fetch.errs, context.Canceled)
	first, err := Capture(context.Background(), cfg)
	if err != nil || first.Attempts != 15 || first.Stopped != "cancelled" {
		t.Fatalf("first %+v error %v", first, err)
	}
	progress, err := ReadManifest(bytes.NewReader(manifest.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Resume = true
	cfg.Recorded = progress
	fetch.calls = 0
	fetch.responses = []transport.Response{ok}
	fetch.errs = nil
	for i := 0; i < 7; i++ {
		fetch.responses = append(fetch.responses, transport.Response{Sent: true, Status: 500}, ok)
	}
	second, err := Capture(context.Background(), cfg)
	if err != nil || second.Stopped != "budget" || second.Attempts != 15 || len(store.ids) != 30 || fetch.calls != 15 {
		t.Fatalf("second %+v error %v calls %d", second, err, fetch.calls)
	}
}

func TestCapture_ExhaustedManifest(t *testing.T) {
	cfg, fetch, _, _, _, _ := configForTest()
	cfg.Resume = true
	cfg.Recorded = map[int]Progress{1: {Attempts: 2}}
	fetch.responses = []transport.Response{{Sent: true, Status: 403}}
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Skipped != 1 || fetch.calls != 1 {
		t.Fatalf("result %+v error %v", result, err)
	}
}
