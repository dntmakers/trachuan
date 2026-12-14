package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_OutcomePrecedence(t *testing.T) {
	cases := []struct {
		name                                    string
		status                                  int
		media, body                             string
		fetchErr                                error
		fragment, overrun, paused, storeFailure bool
		outcome, stop                           string
		ledger                                  ledger.Outcome
		attempts                                int
	}{
		{name: "denial with overrun", status: 403, media: "text/html", fetchErr: transport.ErrTooLarge, overrun: true, paused: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, attempts: 1},
		{name: "oversized redirect", status: 302, media: "text/html", fetchErr: transport.ErrTooLarge, overrun: true, paused: true, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "oversized headers", fetchErr: transport.ErrTooLarge, overrun: true, paused: true, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "oversized 503", status: 503, media: "text/html", fetchErr: transport.ErrTooLarge, overrun: true, paused: true, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "safety refusal", fetchErr: transport.ErrProtocol, paused: true, outcome: "refused", stop: "refused", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "interrupted", fetchErr: context.Canceled, outcome: "interrupted", stop: "cancelled", ledger: ledger.OutcomeInterrupted, attempts: 1},
		{name: "redirect encoding", status: 302, media: "text/html", fetchErr: transport.ErrEncoding, outcome: "redirect", stop: "redirect", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "server failure", status: 503, media: "text/html", outcome: "failed", stop: "failed", ledger: ledger.OutcomeFailure, attempts: 2},
		{name: "unexpected status", status: 418, media: "text/plain", outcome: "unexpected_status", stop: "unexpected_status", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "truncated 503", status: 503, media: "text/html", fetchErr: io.ErrUnexpectedEOF, outcome: "failed", stop: "failed", ledger: ledger.OutcomeFailure, attempts: 2},
		{name: "truncated 200", status: 200, media: "text/html", fetchErr: io.ErrUnexpectedEOF, outcome: "failed", stop: "failed", ledger: ledger.OutcomeFailure, attempts: 2},
		{name: "oversized", status: 200, media: "text/html", fetchErr: transport.ErrTooLarge, overrun: true, paused: true, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "encoding", status: 404, media: "text/html", fetchErr: transport.ErrEncoding, paused: true, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "invalid charset", status: 200, media: "text/html; charset=latin1", body: "Singapore Statutes Online", paused: true, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "fragment missing type", status: 200, body: "body", fragment: true, paused: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, attempts: 1},
		{name: "unsupported", status: 200, media: "application/json", body: "{}", outcome: "unsupported_media", stop: "denied", ledger: ledger.OutcomeSuccess, attempts: 2},
		{name: "html challenge", status: 200, media: "text/html", body: "challenge", paused: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, attempts: 1},
		{name: "bad markup", status: 200, media: "text/html", body: "Singapore Statutes Online <input", paused: true, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "storage failure", status: 200, media: "text/plain", body: "ok", storeFailure: true, paused: true, outcome: "failed", ledger: ledger.OutcomeFailure, attempts: 1},
		{name: "plain 200", status: 200, media: "text/plain", body: "ok", outcome: "recorded", stop: "denied", ledger: ledger.OutcomeSuccess, attempts: 2},
		{name: "missing 404", status: 404, media: "text/plain", body: "missing", outcome: "missing", stop: "denied", ledger: ledger.OutcomeFailure, attempts: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, gate, objects, manifest := configForTest()
			if !tc.fragment {
				skipToAct(&cfg)
			}
			if tc.fragment {
				cfg.Resume = true
				cfg.Recorded = map[int]Progress{}
				for i := 1; i < 14; i++ {
					cfg.Recorded[i] = Progress{Done: true, Attempts: 1}
				}
			}
			response := transport.Response{Sent: true, Status: tc.status, Header: map[string][]string{"Content-Type": {tc.media}}, Body: []byte(tc.body), Overrun: tc.overrun}
			fetch.responses = []transport.Response{response, response}
			fetch.errs = []error{tc.fetchErr, tc.fetchErr}
			if tc.stop == "denied" && tc.outcome != "denied" {
				fetch.responses[1] = transport.Response{Sent: true, Status: 403}
				fetch.errs[1] = nil
			}
			var storageErr error
			if tc.storeFailure {
				storageErr = errors.New("object installation failed")
				objects.failure = storageErr
			}
			result, err := Capture(context.Background(), cfg)
			if (tc.storeFailure && !errors.Is(err, storageErr)) || (!tc.storeFailure && err != nil) || result.Stopped != tc.stop || result.Attempts != tc.attempts {
				t.Fatalf("result %+v err %v", result, err)
			}
			dec := json.NewDecoder(bytes.NewReader(manifest.Bytes()))
			var line manifestLine
			if err = dec.Decode(&line); err != nil {
				t.Fatal(err)
			}
			if line.Outcome != tc.outcome || line.Overrun != tc.overrun {
				t.Fatalf("outcome=%s overrun=%v", line.Outcome, line.Overrun)
			}
			if len(store.completions) == 0 || store.completions[0].Outcome != tc.ledger {
				t.Fatalf("completions %+v want %s", store.completions, tc.ledger)
			}
			if tc.paused && (!store.completions[0].Paused || gate.pauses == 0 || len(objects.bodies) != 0) {
				t.Fatalf("completions %+v pauses %d", store.completions, gate.pauses)
			}
			if tc.outcome == "unsupported_media" && len(objects.bodies) != 0 {
				t.Fatal("stored unsupported body")
			}
		})
	}
}
