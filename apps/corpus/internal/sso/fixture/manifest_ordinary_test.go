package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

func manyWAFActionsLine() manifestLine {
	line := manifestLine{Fixture: 11, URL: Candidates()[10], Attempt: "test-f11-r0", Route: ledger.RouteAct, StartedAt: "2026-01-01T00:00:00Z", Sent: true, Status: 403, Outcome: "denied", Headers: map[string]string{}, PauseReasons: []string{"denied"}, WAFActions: make([]string, 15000)}
	for i := range line.WAFActions {
		line.WAFActions[i] = "challenge"
	}
	return line
}

func TestManifest_ManyWAFActions(t *testing.T) {
	line := manyWAFActionsLine()
	var data bytes.Buffer
	if err := writeManifest(&data, line); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(bytes.NewReader(data.Bytes())); err != nil {
		t.Fatalf("read manifest: %v", err)
	}
}

func TestManifest_RejectsExcessEvidenceOnWrite(t *testing.T) {
	line := manyWAFActionsLine()
	line.WAFActions = make([]string, 700000)
	for i := range line.WAFActions {
		line.WAFActions[i] = "redacted"
	}
	var data bytes.Buffer
	if err := writeManifest(&data, line); err == nil || data.Len() != 0 {
		t.Fatalf("error %v bytes %d", err, data.Len())
	}
}

func TestManifest_RejectsOversizeRead(t *testing.T) {
	line := manyWAFActionsLine()
	line.WAFActions = []string{}
	var encoded bytes.Buffer
	if err := writeManifest(&encoded, line); err != nil {
		t.Fatal(err)
	}
	raw := bytes.TrimSuffix(encoded.Bytes(), []byte("\n"))
	raw = append(raw, bytes.Repeat([]byte(" "), manifestLineLimit-len(raw))...)
	raw = append(raw, '\n')
	boundary := append(bytes.Clone(raw[:len(raw)-2]), '\n')
	if _, err := ReadManifest(bytes.NewReader(boundary)); err != nil {
		t.Fatalf("rejected boundary line: %v", err)
	}
	if _, err := ReadManifest(bytes.NewReader(raw)); err == nil {
		t.Fatal("accepted oversized line")
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err = f.Write(boundary); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Resume: true, Extra: []string{"https://sso.agc.gov.sg/Act/A"}, Recorded: map[int]Progress{1: {Done: true}}, Objects: wiringObjects{fakeObjects: &fakeObjects{}}, Manifest: f}
	if err = recordedLinks(context.Background(), cfg, map[string]bool{}); err != nil {
		t.Fatalf("rejected boundary link source: %v", err)
	}
	if err = f.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err = recordedLinks(context.Background(), cfg, map[string]bool{}); err == nil {
		t.Fatal("accepted oversized link source")
	}
}

func TestManifest_OrdinaryEvidence(t *testing.T) {
	var buf bytes.Buffer
	if err := writeManifest(&buf, manifestLine{Fixture: 1, Outcome: "failed", Headers: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(buf.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	fields["pause_reasons"] = json.RawMessage(`[]`)
	for _, tc := range []struct {
		name   string
		change func(map[string]json.RawMessage)
		valid  bool
	}{
		{"empty", func(map[string]json.RawMessage) {}, true},
		{"missing reasons", func(f map[string]json.RawMessage) { delete(f, "pause_reasons") }, false},
		{"null reasons", func(f map[string]json.RawMessage) { f["pause_reasons"] = json.RawMessage(`null`) }, false},
		{"unknown reason", func(f map[string]json.RawMessage) { f["pause_reasons"] = json.RawMessage(`["other"]`) }, false},
		{"duplicate reasons", func(f map[string]json.RawMessage) { f["pause_reasons"] = json.RawMessage(`["shared","shared"]`) }, false},
		{"unsorted reasons", func(f map[string]json.RawMessage) { f["pause_reasons"] = json.RawMessage(`["storage","shared"]`) }, false},
		{"bad deadline precision", func(f map[string]json.RawMessage) {
			f["pause_reasons"] = json.RawMessage(`["retry_after"]`)
			f["retry_after_until"] = json.RawMessage(`"2026-01-01T00:00:00Z"`)
		}, false},
		{"deadline missing", func(f map[string]json.RawMessage) { f["pause_reasons"] = json.RawMessage(`["retry_after"]`) }, false},
		{"invalid only", func(f map[string]json.RawMessage) { f["pause_reasons"] = json.RawMessage(`["retry_after_review"]`) }, true},
		{"mixed", func(f map[string]json.RawMessage) {
			f["pause_reasons"] = json.RawMessage(`["retry_after","retry_after_review"]`)
			f["retry_after_until"] = json.RawMessage(`"2026-01-01T00:00:00.000000000Z"`)
		}, true},
		{"media missing", func(f map[string]json.RawMessage) {
			f["outcome"] = json.RawMessage(`"recorded"`)
			f["sent"] = json.RawMessage(`true`)
			f["status"] = json.RawMessage(`200`)
			f["sha256"] = json.RawMessage(`"` + strings.Repeat("a", 64) + `"`)
			f["headers"] = json.RawMessage(`{"content-type":"text/html"}`)
		}, false},
		{"unexpected key", func(f map[string]json.RawMessage) { f["unexpected"] = json.RawMessage(`true`) }, false},
		{"retry header without cause", func(f map[string]json.RawMessage) { f["headers"] = json.RawMessage(`{"retry-after":"60"}`) }, false},
		{"unsafe header", func(f map[string]json.RawMessage) { f["headers"] = json.RawMessage(`{"set-cookie":"secret"}`) }, false},
		{"truncated metadata", func(f map[string]json.RawMessage) { f["headers"] = json.RawMessage(`{"etag":"bad"}`) }, false},
		{"waf with non-denial", func(f map[string]json.RawMessage) { f["waf_actions"] = json.RawMessage(`["challenge"]`) }, false},
		{"null location length", func(f map[string]json.RawMessage) {
			f["headers"] = json.RawMessage(`{"location":"redacted"}`)
			f["evidence_incomplete"] = json.RawMessage(`true`)
			f["location_lengths"] = json.RawMessage(`[null]`)
		}, false},
		{"retry with valid final and review only", func(f map[string]json.RawMessage) {
			f["headers"] = json.RawMessage(`{"retry-after":"60"}`)
			f["pause_reasons"] = json.RawMessage(`["retry_after_review"]`)
		}, false},
		{"media mismatch", func(f map[string]json.RawMessage) {
			f["outcome"] = json.RawMessage(`"recorded"`)
			f["sent"] = json.RawMessage(`true`)
			f["status"] = json.RawMessage(`200`)
			f["sha256"] = json.RawMessage(`"` + strings.Repeat("a", 64) + `"`)
			f["media_type"] = json.RawMessage(`"text/plain"`)
			f["headers"] = json.RawMessage(`{"content-type":"text/html"}`)
		}, false},
		{"unexpected object", func(f map[string]json.RawMessage) {
			f["sha256"] = json.RawMessage(`"abc"`)
			f["size"] = json.RawMessage(`1`)
		}, false},
		{"negative bytes", func(f map[string]json.RawMessage) { f["wire_bytes"] = json.RawMessage(`-1`) }, false},
		{"status without send", func(f map[string]json.RawMessage) { f["status"] = json.RawMessage(`200`) }, false},
		{"wrong outcome status", func(f map[string]json.RawMessage) {
			f["sent"] = json.RawMessage(`true`)
			f["status"] = json.RawMessage(`403`)
			f["outcome"] = json.RawMessage(`"failed"`)
		}, false},
		{"redirect wrong status", func(f map[string]json.RawMessage) {
			f["sent"] = json.RawMessage(`true`)
			f["status"] = json.RawMessage(`500`)
			f["outcome"] = json.RawMessage(`"redirect"`)
		}, false},
		{"denial cause absent", func(f map[string]json.RawMessage) {
			f["sent"] = json.RawMessage(`true`)
			f["status"] = json.RawMessage(`403`)
			f["outcome"] = json.RawMessage(`"denied"`)
			f["pause_reasons"] = json.RawMessage(`["shared"]`)
		}, false},
		{"recorded with denied cause", func(f map[string]json.RawMessage) {
			f["outcome"] = json.RawMessage(`"recorded"`)
			f["sent"] = json.RawMessage(`true`)
			f["status"] = json.RawMessage(`200`)
			f["sha256"] = json.RawMessage(`"` + strings.Repeat("a", 64) + `"`)
			f["media_type"] = json.RawMessage(`"text/html"`)
			f["headers"] = json.RawMessage(`{"content-type":"text/html"}`)
			f["pause_reasons"] = json.RawMessage(`["denied"]`)
		}, false},
		{"recorded with invalid body cause", func(f map[string]json.RawMessage) {
			f["outcome"] = json.RawMessage(`"recorded"`)
			f["sent"] = json.RawMessage(`true`)
			f["status"] = json.RawMessage(`200`)
			f["sha256"] = json.RawMessage(`"` + strings.Repeat("a", 64) + `"`)
			f["media_type"] = json.RawMessage(`"text/html"`)
			f["headers"] = json.RawMessage(`{"content-type":"text/html"}`)
			f["pause_reasons"] = json.RawMessage(`["invalid_body"]`)
		}, false},
		{"storage cause without response", func(f map[string]json.RawMessage) { f["pause_reasons"] = json.RawMessage(`["storage"]`) }, false},
		{"deadline before final date", func(f map[string]json.RawMessage) {
			f["headers"] = json.RawMessage(`{"retry-after":"Fri, 02 Jan 2026 00:00:00 GMT"}`)
			f["pause_reasons"] = json.RawMessage(`["retry_after"]`)
			f["retry_after_until"] = json.RawMessage(`"2026-01-01T00:00:00.000000000Z"`)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := make(map[string]json.RawMessage, len(fields))
			for k, v := range fields {
				f[k] = v
			}
			tc.change(f)
			raw, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			_, err = ReadManifest(bytes.NewReader(append(raw, '\n')))
			if (err == nil) != tc.valid {
				t.Fatalf("valid %v: %v", tc.valid, err)
			}
		})
	}
}
