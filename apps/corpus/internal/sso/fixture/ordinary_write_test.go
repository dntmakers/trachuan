package fixture

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_RetainedMediaEvidence(t *testing.T) {
	cfg, fetch, store, _, objects, manifest := configForTest()
	contentType := "text/html; extra=" + strings.Repeat("x", 2050)
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {contentType}}, Body: []byte("Singapore Statutes Online <p>body</p>")}}
	_, _, _, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var line manifestLine
	if err = json.Unmarshal(manifest.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if line.Outcome != "recorded" || line.MediaType != "text/html" || line.Headers["content-type"] != "" || !line.EvidenceIncomplete || line.PauseReasons == nil || len(line.PauseReasons) != 0 || len(objects.bodies) != 1 || len(store.completions) != 1 {
		t.Fatalf("line %+v objects %d", line, len(objects.bodies))
	}
	fields, err := uniqueFields(manifest.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if validateErr := validateOrdinaryEvidence(fields); validateErr != nil {
		t.Fatal(validateErr)
	}
}

func TestCapture_SanitizedMarkerRequired(t *testing.T) {
	cfg, fetch, store, gate, objects, manifest := configForTest()
	fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/html"}}, Body: []byte(`<script>token="Singapore Statutes Online"</script><p>body</p>`)}}
	_, repeat, stop, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || repeat || stop != "invalid_body" || line.Outcome != "invalid_body" || gate.pauses == 0 || len(objects.bodies) != 0 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeFailure || !store.completions[0].Paused {
		t.Fatalf("outcome %s stop %s error %v objects %d", line.Outcome, stop, err, len(objects.bodies))
	}
}

func TestCapture_RetryAfterEvidence(t *testing.T) {
	received := time.Date(2026, 12, 13, 0, 0, 0, 123, time.UTC)
	for _, tc := range []struct {
		name     string
		values   []admission.RetryAfter
		want     []string
		deadline string
	}{
		{"valid", []admission.RetryAfter{{Value: "60", ReceivedAt: received}}, []string{"retry_after"}, "2026-12-13T00:01:00.000000123Z"},
		{"invalid", []admission.RetryAfter{{Value: "", ReceivedAt: received}}, []string{"retry_after_review"}, ""},
		{"invalid-receipt", []admission.RetryAfter{{Value: "60"}}, []string{"retry_after_review"}, ""},
		{"mixed", []admission.RetryAfter{{Value: "60", ReceivedAt: received}, {Value: "bad", ReceivedAt: received}, {Value: "120", ReceivedAt: received.Add(time.Second)}}, []string{"retry_after", "retry_after_review"}, "2026-12-13T00:02:01.000000123Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, fetch, store, gate, _, manifest := configForTest()
			cfg.Gate = joinedGate{fakeGate: gate, failure: admission.ErrPaused}
			header := map[string][]string(nil)
			if tc.name == "invalid-receipt" {
				header = map[string][]string{"Retry-After": {"60"}}
			}
			fetch.responses = []transport.Response{{Sent: true, Status: 302, Header: header, RetryAfter: tc.values}}
			_, repeat, stop, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
			var line manifestLine
			if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if err != nil || repeat || stop != "paused" || line.Outcome != "redirect" || !reflect.DeepEqual(line.PauseReasons, tc.want) || line.RetryAfterUntil != tc.deadline || len(store.completions) != 1 || !store.completions[0].Paused {
				t.Fatalf("line %+v stop %s error %v", line, stop, err)
			}
			fields, parseErr := uniqueFields(manifest.Bytes())
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			if validateErr := validateOrdinaryEvidence(fields); validateErr != nil {
				t.Fatal(validateErr)
			}
		})
	}
}
