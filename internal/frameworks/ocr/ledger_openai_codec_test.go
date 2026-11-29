package ocr

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAIComplete_ZeroCostEncoding(t *testing.T) {
	claude := ledgerRecord{Kind: "complete", RunID: "run", ID: "id", At: "time", Evidence: "digest"}
	data, err := json.Marshal(claude)
	if err != nil || string(data) != `{"kind":"complete","run_id":"run","sequence":0,"id":"id","at":"time","evidence_sha256":"digest"}` {
		t.Fatalf("Claude encoding changed: %s, %v", data, err)
	}
	claude.Usage = &OpenAIUsage{}
	data, err = json.Marshal(claude)
	if err != nil || !bytes.Contains(data, []byte(`"cost_microusd":0`)) {
		t.Fatalf("OpenAI zero cost missing: %s, %v", data, err)
	}
	missing := bytes.Replace(data, []byte(`"cost_microusd":0,`), nil, 1)
	var decoded ledgerRecord
	if err = json.Unmarshal(missing, &decoded); err != nil {
		t.Fatal(err)
	}
	reencoded, err := json.Marshal(decoded)
	if err != nil || bytes.Equal(missing, reencoded) {
		t.Fatal("missing cost would pass canonical ledger decoding")
	}
}

func TestOpenAIRecords_Bounds(t *testing.T) {
	usage := &OpenAIUsage{Model: strings.Repeat("m", 256), ServiceTier: strings.Repeat("t", 256), PriceVersion: strings.Repeat("v", 256), Input: 9223372036854775807, Cached: 9223372036854775807, TTL30mTokens: 9223372036854775807, TTL12hTokens: 9223372036854775807, Output: 9223372036854775807, Reasoning: 9223372036854775807, Total: 9223372036854775807}
	record := ledgerRecord{Kind: "complete", ID: strings.Repeat("a", 32), RunID: strings.Repeat("b", 32), Previous: strings.Repeat("c", 64), At: "2026-12-01T00:00:00Z", Evidence: strings.Repeat("d", 64), Failure: "invalid_result", Cost: 9223372036854775807, Usage: usage}
	data, err := json.Marshal(record)
	if err != nil || validateRecordBounds(record) != nil || int64(len(data)+1) >= attemptLedgerReserve {
		t.Fatal("largest complete exceeds reservation")
	}
	attempt := ledgerRecord{Kind: "openai", ID: strings.Repeat("a", 32), CheckKey: strings.Repeat("b", 64), InputDigest: strings.Repeat("c", 64)}
	if _, err = decodeOpenAIEvidence(bytes.Repeat([]byte{' '}, 16*1024*1024+1), attempt); err == nil {
		t.Fatal("accepted oversized evidence")
	}
}

func TestOpenAIEvidence_ClosedEncoding(t *testing.T) {
	attempt := ledgerRecord{Kind: "openai", ID: strings.Repeat("a", 32), CheckKey: strings.Repeat("b", 64), InputDigest: strings.Repeat("c", 64)}
	usage := OpenAIUsage{Input: 1, Total: 1, Model: currentOpenAIRecipe().Model, ServiceTier: currentOpenAIRecipe().ServiceTier, PriceVersion: currentOpenAIRecipe().PriceVersion}
	evidence := openAICheckEvidence{Version: 2, Attempt: attempt.ID, CheckKey: attempt.CheckKey, InputDigest: attempt.InputDigest, Usage: &usage, Failure: "invalid_result"}
	data, err := encodeOpenAIEvidence(evidence, attempt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = decodeOpenAIEvidence(data, attempt); err != nil {
		t.Fatal(err)
	}
	if err := validateRecordBounds(ledgerRecord{Kind: "complete", Usage: &OpenAIUsage{Model: strings.Repeat("x", 257)}}); err == nil {
		t.Fatal("accepted oversized usage field")
	}
	for name, bad := range map[string][]byte{
		"missing": bytes.Replace(data, []byte(`"cached_tokens":0,`), nil, 1),
		"extra":   bytes.Replace(data, []byte(`"cached_tokens":0`), []byte(`"cached_tokens":0,"extra":0`), 1),
		"order":   bytes.Replace(data, []byte(`"input_tokens":1,"cached_tokens":0`), []byte(`"cached_tokens":0,"input_tokens":1`), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeOpenAIEvidence(bad, attempt); err == nil {
				t.Fatal("accepted malformed evidence")
			}
		})
	}
}
