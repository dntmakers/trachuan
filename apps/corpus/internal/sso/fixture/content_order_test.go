package fixture

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_RawWAFHeader(t *testing.T) {
	for _, status := range []int{200, 302, 404, 503} {
		got := decide(transport.Response{Status: status, Header: http.Header{"x-AmZn-wAf-AcTiOn": {""}}}, nil, ledger.RouteAct)
		if got.outcome != "denied" {
			t.Errorf("status %d outcome %s", status, got.outcome)
		}
	}
}

func TestCapture_HeaderEvidenceUsesFullValues(t *testing.T) {
	cfg, fetch, _, _, _, manifest := configForTest()
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: http.Header{"Content-Type": {"text/plain; x=" + strings.Repeat("a", 5000)}, "Location": {"/Act/A", "/Act/B"}, "Set-Cookie": {"secret-cookie"}}, Body: []byte("text")}}
	_, repeat, stop, err := runAttempt(context.Background(), cfg, 1, "https://sso.agc.gov.sg/Act/PSA2019", ledger.RouteAct, 0, nil)
	if err != nil || repeat || stop != "" {
		t.Fatalf("repeat=%v stop=%s error=%v", repeat, stop, err)
	}
	var line manifestLine
	if err = json.Unmarshal(manifest.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if line.Outcome != "recorded" || !line.EvidenceIncomplete || line.Headers["location"] != "redacted" || len(line.LocationLengths) != 2 || line.Headers["content-type"] != "" || strings.Contains(manifest.String(), "secret-cookie") {
		t.Fatalf("unsafe or incomplete evidence: %+v", line)
	}
}

func TestCapture_ContentOrder(t *testing.T) {
	tests := []struct {
		name                   string
		status                 int
		types                  []string
		body                   string
		waf, overrun, fragment bool
		fetchErr               error
		outcome, stop          string
		ledger                 ledger.Outcome
		paused, repeat         bool
	}{
		{name: "waf 200", status: 200, types: []string{"text/html"}, waf: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "waf 302", status: 302, waf: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "waf 404", status: 404, waf: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "waf 503 overrun", status: 503, waf: true, overrun: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "missing type overrun", status: 200, overrun: true, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "missing type decode", status: 200, fetchErr: transport.ErrDecode, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "two types", status: 200, types: []string{"text/plain", "text/html"}, body: "ok", outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "bad type", status: 200, types: []string{"not-a-type"}, outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "xhtml 200", status: 200, types: []string{"application/xhtml+xml"}, body: "<p>ok</p>", outcome: "unsupported_media", ledger: ledger.OutcomeSuccess},
		{name: "xhtml 404", status: 404, types: []string{"application/xhtml+xml"}, outcome: "unsupported_media", ledger: ledger.OutcomeFailure},
		{name: "unknown 404", status: 404, outcome: "unsupported_media", ledger: ledger.OutcomeFailure},
		{name: "unsupported before decode", status: 200, types: []string{"application/json"}, fetchErr: transport.ErrDecode, outcome: "unsupported_media", ledger: ledger.OutcomeSuccess},
		{name: "bad charset before marker", status: 200, types: []string{"text/html; charset=latin1"}, body: "no marker", outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "bad charset syntax", status: 200, types: []string{"text/html; charset="}, body: "no marker", outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "invalid utf8 before marker", status: 200, types: []string{"text/html"}, body: string([]byte{0xff}), outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "in-document charset before marker", status: 200, types: []string{"text/html"}, body: `<meta charset="latin1">`, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "xml charset before marker", status: 200, types: []string{"text/html"}, body: `<?xml version="1.0" encoding="latin1"?>`, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "late bad charset", status: 200, types: []string{"text/html; other=" + strings.Repeat("a", 3000) + "; charset=latin1"}, body: "no marker", outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "decode before marker", status: 200, types: []string{"text/html"}, fetchErr: transport.ErrDecode, outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "fragment no marker", status: 200, types: []string{"text/html"}, body: "<p>fragment</p>", fragment: true, outcome: "recorded", ledger: ledger.OutcomeSuccess},
		{name: "plain no marker", status: 200, types: []string{"text/plain"}, body: "plain", outcome: "recorded", ledger: ledger.OutcomeSuccess},
		{name: "marker before malformed", status: 200, types: []string{"text/html"}, body: "<input", outcome: "denied", stop: "denied", ledger: ledger.OutcomeDenied, paused: true},
		{name: "malformed after marker", status: 200, types: []string{"text/html"}, body: "Singapore Statutes Online <input", outcome: "invalid_body", stop: "invalid_body", ledger: ledger.OutcomeFailure, paused: true},
		{name: "redirect opaque", status: 302, types: []string{"text/html"}, body: string([]byte{0xff}), fetchErr: transport.ErrDecode, outcome: "redirect", stop: "redirect", ledger: ledger.OutcomeFailure},
		{name: "server opaque", status: 503, types: []string{"text/html"}, body: string([]byte{0xff}), fetchErr: transport.ErrDecode, outcome: "failed", ledger: ledger.OutcomeFailure, repeat: true},
		{name: "unexpected", status: 418, outcome: "unexpected_status", stop: "unexpected_status", ledger: ledger.OutcomeFailure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, gate, objects, manifest := configForTest()
			headers := http.Header{}
			if tc.types != nil {
				headers["Content-Type"] = tc.types
			}
			if tc.waf {
				headers["X-Amzn-Waf-Action"] = []string{""}
			}
			raw, err := json.Marshal(map[string]any{"Sent": true, "Status": tc.status, "Header": headers, "Body": []byte(tc.body), "Overrun": tc.overrun})
			if err != nil {
				t.Fatal(err)
			}
			var response transport.Response
			if err = json.Unmarshal(raw, &response); err != nil {
				t.Fatalf("multi-value headers unsupported: %v", err)
			}
			fetch.responses = []transport.Response{response}
			fetch.errs = []error{tc.fetchErr}
			route := ledger.RouteAct
			url := "https://sso.agc.gov.sg/Act/PSA2019"
			if tc.fragment {
				route = ledger.RouteFragment
				url = "https://sso.agc.gov.sg/Act/PSA2019?ProvIds=Sc1-"
			}
			_, repeat, stop, err := runAttempt(context.Background(), cfg, 1, url, route, 0, nil)
			if err != nil || repeat != tc.repeat || stop != tc.stop {
				t.Fatalf("repeat=%v stop=%s err=%v", repeat, stop, err)
			}
			var line manifestLine
			if err = json.Unmarshal(manifest.Bytes(), &line); err != nil {
				t.Fatal(err)
			}
			if line.Outcome != tc.outcome || len(store.completions) != 1 || store.completions[0].Outcome != tc.ledger || store.completions[0].Paused != tc.paused || (gate.pauses > 0) != tc.paused {
				t.Fatalf("line=%s ledger=%+v pauses=%d", line.Outcome, store.completions, gate.pauses)
			}
			if tc.outcome == "unsupported_media" && len(objects.bodies) != 0 {
				t.Fatal("unsupported content stored")
			}
			if tc.overrun && !store.completions[0].Overrun {
				t.Fatal("overrun lost")
			}
		})
	}
}
