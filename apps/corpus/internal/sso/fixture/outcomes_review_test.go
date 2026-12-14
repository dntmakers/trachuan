package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_OutcomePrecedence(t *testing.T) {
	cases := []struct {
		name          string
		status        int
		media, body   string
		fetchErr      error
		fragment      bool
		outcome, stop string
		denied        bool
		attempts      int
	}{
		{"denial with overrun", 403, "text/html", "", transport.ErrTooLarge, false, "denied", "denied", true, 1},
		{"oversized redirect", 302, "text/html", "", transport.ErrTooLarge, false, "invalid_body", "invalid_body", true, 1},
		{"oversized headers", 0, "", "", transport.ErrTooLarge, false, "invalid_body", "invalid_body", true, 1},
		{"oversized 503", 503, "text/html", "", transport.ErrTooLarge, false, "invalid_body", "invalid_body", true, 1},
		{"redirect encoding", 302, "text/html", "", transport.ErrEncoding, false, "redirect", "redirect", false, 1},
		{"truncated 503", 503, "text/html", "", io.ErrUnexpectedEOF, false, "failed", "failed", false, 2},
		{"truncated 200", 200, "text/html", "", io.ErrUnexpectedEOF, false, "failed", "failed", false, 2},
		{"oversized", 200, "text/html", "", transport.ErrTooLarge, false, "invalid_body", "invalid_body", true, 1},
		{"encoding", 404, "text/html", "", transport.ErrEncoding, false, "invalid_body", "invalid_body", true, 1},
		{"fragment missing type", 200, "", "body", nil, true, "denied", "denied", true, 1},
		{"unsupported", 200, "application/json", "{}", nil, false, "unsupported_media", "denied", false, 2},
		{"html challenge", 200, "text/html", "challenge", nil, false, "denied", "denied", true, 1},
		{"bad markup", 200, "text/html", "Singapore Statutes Online <input", nil, false, "invalid_body", "invalid_body", true, 1},
		{"plain 200", 200, "text/plain", "ok", nil, false, "recorded", "denied", false, 2},
		{"missing 404", 404, "text/plain", "missing", nil, false, "missing", "denied", false, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, gate, objects, manifest := configForTest()
			if tc.fragment {
				cfg.Resume = true
				cfg.Recorded = map[int]Progress{}
				for i := 1; i < 14; i++ {
					cfg.Recorded[i] = Progress{Done: true, Attempts: 1}
				}
			}
			response := transport.Response{Sent: true, Status: tc.status, Header: map[string]string{"content-type": tc.media}, Body: []byte(tc.body)}
			fetch.responses = []transport.Response{response, response}
			fetch.errs = []error{tc.fetchErr, tc.fetchErr}
			if tc.stop == "denied" && !tc.denied {
				fetch.responses[1] = transport.Response{Sent: true, Status: 403}
				fetch.errs[1] = nil
			}
			result, err := Capture(context.Background(), cfg)
			if err != nil || result.Stopped != tc.stop || result.Attempts != tc.attempts {
				t.Fatalf("result %+v err %v", result, err)
			}
			dec := json.NewDecoder(bytes.NewReader(manifest.Bytes()))
			var line manifestLine
			if err = dec.Decode(&line); err != nil {
				t.Fatal(err)
			}
			if line.Outcome != tc.outcome {
				t.Fatalf("outcome %s", line.Outcome)
			}
			if tc.denied && (len(store.completions) == 0 || store.completions[0].Outcome != ledger.OutcomeDenied || !store.completions[0].Paused || gate.pauses != 1 || len(objects.bodies) != 0) {
				t.Fatalf("completions %+v pauses %d", store.completions, gate.pauses)
			}
			if tc.outcome == "unsupported_media" && len(objects.bodies) != 0 {
				t.Fatal("stored unsupported body")
			}
		})
	}
}
