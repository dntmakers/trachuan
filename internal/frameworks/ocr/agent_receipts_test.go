package ocr

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAgentReceipts_ValidateBindings(t *testing.T) {
	reply := []byte(`{"ok":true}`)
	at := "2026-12-01T10:00:00Z"
	receipt := agentReceipt{Batch: 1, ModelID: "model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: at}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	raw := append(data, '\n')
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	got, model, err := validateAgentReceipts(raw, [][]byte{reply}, start, end)
	if err != nil || model != "model" || len(got) != 1 {
		t.Fatalf("receipts=%v model=%s err=%v", got, model, err)
	}
	for name, input := range map[string][]byte{
		"missing newline": data,
		"duplicate":       append(append([]byte{}, raw...), raw...),
		"unknown field":   []byte(strings.Replace(string(raw), `"batch":1`, `"batch":1,"extra":1`, 1)),
		"bad digest":      []byte(strings.Replace(string(raw), receipt.SHA256, strings.Repeat("a", 64), 1)),
		"bad size":        []byte(strings.Replace(string(raw), `"size":11`, `"size":12`, 1)),
		"outside window":  []byte(strings.Replace(string(raw), at, "2026-12-02T00:00:00Z", 1)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, e := validateAgentReceipts(input, [][]byte{reply}, start, end); e == nil {
				t.Fatal("accepted invalid receipts")
			}
		})
	}
}

func TestAgentReceipts_RequireEveryBatchAndOneModel(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	replies := [][]byte{[]byte("one"), []byte("two")}
	makeLine := func(batch int, model string) []byte {
		r := agentReceipt{Batch: batch, ModelID: model, SHA256: hashLine(replies[batch-1]), Size: int64(len(replies[batch-1])), DispatchedAt: start.Format(time.RFC3339Nano)}
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return append(b, '\n')
	}
	one, two := makeLine(1, "model"), makeLine(2, "model")
	if _, _, err := validateAgentReceipts(append(append([]byte{}, two...), one...), replies, start, start.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	badOne := []byte(strings.Replace(string(one), hashLine(replies[0]), strings.Repeat("a", 64), 1))
	badTwo := []byte(strings.Replace(string(two), hashLine(replies[1]), strings.Repeat("b", 64), 1))
	_, _, bothErr := validateAgentReceipts(append(badOne, badTwo...), replies, start, start.AddDate(0, 0, 1))
	joined, ok := bothErr.(interface{ Unwrap() []error })
	if !ok || len(joined.Unwrap()) != 2 {
		t.Fatalf("failed batches: %v", bothErr)
	}
	_, _, missingErr := validateAgentReceipts(one, replies, start, start.AddDate(0, 0, 1))
	var missingBatch *AgentBatchError
	if !errors.As(missingErr, &missingBatch) || missingBatch.Batch != 2 {
		t.Fatalf("missing receipt error: %v", missingErr)
	}
	_, _, emptyModelErr := validateAgentReceipts(append(append([]byte{}, one...), makeLine(2, "")...), replies, start, start.AddDate(0, 0, 1))
	var emptyModelBatch *AgentBatchError
	if !errors.As(emptyModelErr, &emptyModelBatch) || emptyModelBatch.Batch != 2 {
		t.Fatalf("empty model error: %v", emptyModelErr)
	}
	_, _, mixedErr := validateAgentReceipts(append(append([]byte{}, one...), makeLine(2, "other")...), replies, start, start.AddDate(0, 0, 1))
	var mixedBatch *AgentBatchError
	if mixedErr == nil || errors.As(mixedErr, &mixedBatch) {
		t.Fatalf("mixed model error: %v", mixedErr)
	}
	for _, bad := range [][]byte{one, append(append([]byte{}, one...), one...), append(append([]byte{}, one...), makeLine(2, "other")...)} {
		if _, _, err := validateAgentReceipts(bad, replies, start, start.AddDate(0, 0, 1)); err == nil {
			t.Fatal("accepted invalid batch receipts")
		}
	}
}

func TestAgentReceipts_RejectEmptyAndOversizedReply(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, reply := range [][]byte{{}, make([]byte, 262145)} {
		r := agentReceipt{Batch: 1, ModelID: "model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: at.Format(time.RFC3339Nano)}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = validateAgentReceipts(append(raw, '\n'), [][]byte{reply}, at, at.AddDate(0, 0, 1)); err == nil {
			t.Fatal("accepted invalid reply size")
		}
	}
}
