package fixture

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_RevokedPermissionAfterReservation(t *testing.T) {
	cfg, fetch, store, gate, _, manifest := configForTest()
	fetch.responses = []transport.Response{{Sent: false}}
	fetch.errs = []error{admission.ErrPermissionRevoked}
	result, err := Capture(context.Background(), cfg)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || result.Stopped != "permission" || fetch.calls != 1 || len(store.reservations) != 1 || len(store.completions) != 1 || store.completions[0].Sent || store.completions[0].Outcome != ledger.OutcomeRefused || !store.completions[0].Paused || line.Outcome != "refused" || gate.pauses == 0 {
		t.Fatalf("result %+v error %v line %+v completions %+v", result, err, line, store.completions)
	}
}

func TestCapture_PartialDenialStops(t *testing.T) {
	cfg, fetch, store, _, _, _ := configForTest()
	skipToAct(&cfg)
	fetch.responses = []transport.Response{{Sent: true, Status: 403, PartialHeaders: true}, {Sent: true, Status: 200}}
	fetch.errs = []error{io.ErrUnexpectedEOF, nil}
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Stopped != "denied" || fetch.calls != 1 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeDenied {
		t.Fatalf("result %+v error %v calls %d completions %+v", result, err, fetch.calls, store.completions)
	}
}

func TestCapture_PartialMediaPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name          string
		header        http.Header
		cause         error
		overrun       bool
		outcome, stop string
		repeat        bool
	}{
		{"unknown-media", nil, io.ErrUnexpectedEOF, false, "failed", "", true},
		{"protocol-before-media", nil, transport.ErrProtocol, false, "refused", "refused", false},
		{"overrun-before-media", nil, transport.ErrTooLarge, true, "invalid_body", "invalid_body", false},
		{"cancel-before-media", nil, context.Canceled, false, "interrupted", "cancelled", false},
		{"valid-media-incomplete", http.Header{"Content-Type": {"text/plain"}}, io.ErrUnexpectedEOF, false, "failed", "", true},
		{"malformed-media", http.Header{"Content-Type": {"not-a-media-type"}}, io.ErrUnexpectedEOF, false, "denied", "denied", false},
		{"duplicate-media", http.Header{"Content-Type": {"text/plain", "text/html"}}, io.ErrUnexpectedEOF, false, "denied", "denied", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, _, _, _, manifest := configForTest()
			fetch.responses = []transport.Response{{Sent: true, Status: 200, PartialHeaders: true, RejectedHeaders: tc.header, Overrun: tc.overrun}}
			fetch.errs = []error{tc.cause}
			_, repeat, stop, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
			var line manifestLine
			if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if err != nil || line.Outcome != tc.outcome || stop != tc.stop || repeat != tc.repeat {
				t.Fatalf("outcome %s stop %s repeat %v error %v", line.Outcome, stop, repeat, err)
			}
			if line.Headers["content-type"] != "" {
				t.Fatal("partial media persisted")
			}
		})
	}
}
