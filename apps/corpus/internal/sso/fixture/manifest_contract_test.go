package fixture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestManifest_WAFActionsContract(t *testing.T) {
	var encoded bytes.Buffer
	if err := writeManifest(&encoded, manifestLine{Fixture: 1, Outcome: "denied", Sent: true, Status: 403, Headers: map[string]string{}, PauseReasons: []string{"denied"}}); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["waf_actions"]) != "[]" {
		t.Errorf("missing empty WAF action list: %s", encoded.Bytes())
	}
	for _, raw := range []string{`null`, `"challenge"`, `["unknown"]`, `[null]`} {
		fields["waf_actions"] = json.RawMessage(raw)
		line, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ReadManifest(bytes.NewReader(append(line, '\n'))); err == nil {
			t.Errorf("accepted waf_actions %s", raw)
		}
	}
	fields["waf_actions"] = json.RawMessage(`["challenge"]`)
	fields["outcome"] = json.RawMessage(`"recorded"`)
	fields["status"] = json.RawMessage(`200`)
	fields["media_type"] = json.RawMessage(`"text/html"`)
	fields["headers"] = json.RawMessage(`{"content-type":"text/html"}`)
	fields["sha256"] = json.RawMessage(`"` + strings.Repeat("a", 64) + `"`)
	fields["pause_reasons"] = json.RawMessage(`[]`)
	inconsistent, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReadManifest(bytes.NewReader(append(inconsistent, '\n'))); err == nil {
		t.Error("accepted WAF action on recorded outcome")
	}
	fields["outcome"] = json.RawMessage(`"denied"`)
	fields["status"] = json.RawMessage(`403`)
	fields["sha256"] = json.RawMessage(`""`)
	fields["pause_reasons"] = json.RawMessage(`["denied"]`)
	delete(fields, "media_type")
	fields["headers"] = json.RawMessage(`{"X-Amzn-Waf-Action":"challenge"}`)
	inconsistent, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReadManifest(bytes.NewReader(append(inconsistent, '\n'))); err == nil {
		t.Error("accepted WAF action in headers")
	}
	delete(fields, "waf_actions")
	line, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReadManifest(bytes.NewReader(append(line, '\n'))); err == nil {
		t.Error("accepted missing waf_actions")
	}
}

func TestManifest_OverrunAndOutcomes(t *testing.T) {
	for _, outcome := range []string{"recorded", "missing", "unsupported_media", "redirect", "denied", "failed", "unexpected_status", "invalid_body", "interrupted", "refused"} {
		t.Run(outcome, func(t *testing.T) {
			var line manifestLine
			if err := json.Unmarshal([]byte(`{"fixture":1,"outcome":"`+outcome+`","overrun":true}`), &line); err != nil {
				t.Fatal(err)
			}
			line.Headers = map[string]string{}
			line.PauseReasons = []string{}
			line.Overrun = false
			switch outcome {
			case "recorded", "unsupported_media":
				line.Sent, line.Status = true, 200
			case "missing":
				line.Sent, line.Status = true, 404
			case "redirect":
				line.Sent, line.Status = true, 302
			case "unexpected_status":
				line.Sent, line.Status = true, 400
			case "denied":
				line.Sent, line.Status, line.PauseReasons = true, 403, []string{"denied"}
			case "invalid_body":
				line.Sent, line.Status, line.Overrun, line.PauseReasons = true, 200, true, []string{"invalid_body"}
			case "refused":
				line.PauseReasons = []string{"refused"}
			}
			if outcome == "recorded" || outcome == "missing" {
				line.MediaType = "text/html"
				line.SHA256 = strings.Repeat("a", 64)
				line.Headers["content-type"] = "text/html"
			}
			var encoded bytes.Buffer
			if err := writeManifest(&encoded, line); err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded.Bytes(), &fields); err != nil {
				t.Fatal(err)
			}
			if string(fields["overrun"]) != fmt.Sprint(line.Overrun) {
				t.Fatalf("overrun lost: %s", encoded.Bytes())
			}
			progress, err := ReadManifest(&encoded)
			if err != nil {
				t.Fatalf("round trip: %v", err)
			}
			done := outcome == "recorded" || outcome == "missing" || outcome == "unsupported_media" || outcome == "redirect" || outcome == "unexpected_status"
			if progress[1].Done != done {
				t.Fatalf("outcome %s progress %+v", outcome, progress[1])
			}
		})
	}
	var buf bytes.Buffer
	if err := writeManifest(&buf, manifestLine{Fixture: 1, Outcome: "not-an-outcome", Headers: map[string]string{}, PauseReasons: []string{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(&buf); err == nil {
		t.Fatal("unknown outcome accepted")
	}
}

func TestManifest_RequiresOverrun(t *testing.T) {
	var buf bytes.Buffer
	if err := writeManifest(&buf, manifestLine{Fixture: 1, Outcome: "failed", Headers: map[string]string{}, PauseReasons: []string{}}); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(buf.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["overrun"]) != "false" {
		t.Fatalf("default overrun: %s", fields["overrun"])
	}
	fields["overrun"] = json.RawMessage("null")
	invalid, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	invalid = append(invalid, '\n')
	if _, readErr := ReadManifest(bytes.NewReader(invalid)); readErr == nil {
		t.Fatal("null overrun accepted")
	}
	delete(fields, "overrun")
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if _, err := ReadManifest(bytes.NewReader(data)); err == nil {
		t.Fatal("missing overrun accepted")
	}
}
