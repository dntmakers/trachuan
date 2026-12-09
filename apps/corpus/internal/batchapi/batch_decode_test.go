package batchapi

import (
	"testing"
	"time"
)

func TestDecodeBatch_RequiresExactEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body, expected string
		requireStatus, valid bool
	}{
		{name: "create receipt", body: `{"id":"batch_synthetic","type":"message_batch","created_at":"2099-01-01T00:00:00Z","processing_status":"in_progress","request_counts":{"processing":2,"succeeded":0,"errored":0,"canceled":0,"expired":0}}`, valid: true},
		{name: "get snapshot", body: `{"id":"batch_synthetic","processing_status":"ended"}`, expected: "batch_synthetic", requireStatus: true, valid: true},
		{name: "fractional count", body: `{"id":"batch_synthetic","request_counts":{"processing":1.5}}`},
		{name: "negative count", body: `{"id":"batch_synthetic","request_counts":{"succeeded":-1}}`},
		{name: "string count", body: `{"id":"batch_synthetic","request_counts":{"errored":"1"}}`},
		{name: "null count", body: `{"id":"batch_synthetic","request_counts":{"expired":null}}`},
		{name: "null counts", body: `{"id":"batch_synthetic","request_counts":null}`},
		{name: "case variant count", body: `{"id":"batch_synthetic","request_counts":{"processing":1,"Processing":2}}`},
		{name: "unrecognized status", body: `{"id":"batch_synthetic","processing_status":"paused"}`, expected: "batch_synthetic", requireStatus: true},
		{name: "missing status", body: `{"id":"batch_synthetic"}`, expected: "batch_synthetic", requireStatus: true},
		{name: "other batch", body: `{"id":"batch_other","processing_status":"ended"}`, expected: "batch_synthetic", requireStatus: true},
		{name: "error envelope", body: `{"id":"batch_synthetic","error":{"type":"api_error"}}`},
		{name: "other type", body: `{"id":"batch_synthetic","type":"message"}`},
		{name: "case variant id", body: `{"id":"batch_synthetic","ID":"batch_other"}`},
		{name: "invalid time", body: `{"id":"batch_synthetic","created_at":"yesterday"}`},
		{name: "trailing data", body: `{"id":"batch_synthetic"}{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := DecodeBatch([]byte(tc.body), tc.requireStatus, tc.expected)
			if (err == nil) != tc.valid {
				t.Fatalf("batch %+v error %v", b, err)
			}
			if tc.valid && b.ID != "batch_synthetic" {
				t.Fatalf("identity %q", b.ID)
			}
		})
	}
}

func TestDecodeBatch_KeepsCreationTime(t *testing.T) {
	b, err := DecodeBatch([]byte(`{"id":"batch_synthetic","created_at":"2099-01-01T00:00:00.123456Z","processing_status":"in_progress"}`), true, "")
	if err != nil || !b.CreatedAt.Equal(time.Date(2099, 1, 1, 0, 0, 0, 123456000, time.UTC)) || b.ProcessingStatus != "in_progress" {
		t.Fatalf("batch %+v error %v", b, err)
	}
}

func TestDecodeBatch_AcceptsClassificationShapes(t *testing.T) {
	for name, body := range map[string]string{
		"minimal create":       `{"id":"batch_synthetic"}`,
		"null optional fields": `{"id":"batch_synthetic","type":null,"error":null,"created_at":null,"processing_status":null}`,
		"unknown fields":       `{"id":"batch_synthetic","processing_status":"ended","results_url":7,"ended_at":"not a time","expires_at":{},"archived_at":[],"cancel_initiated_at":true,"extra":{"nested":[1,2]}}`,
		"unknown counts":       `{"id":"batch_synthetic","processing_status":"canceling","request_counts":{"processing":0,"later":"x"}}`,
		"zero counts":          `{"id":"batch_synthetic","request_counts":{"processing":0,"succeeded":0,"errored":0,"canceled":0,"expired":0}}`,
		"offset time":          `{"id":"batch_synthetic","created_at":"2099-01-01T07:00:00+07:00","processing_status":"in_progress"}`,
		"unrecognized status":  `{"id":"batch_synthetic","processing_status":"paused"}`,
	} {
		t.Run(name, func(t *testing.T) {
			b, err := DecodeBatch([]byte(body), false, "")
			if err != nil || b.ID != "batch_synthetic" {
				t.Fatalf("batch %+v error %v", b, err)
			}
		})
	}
}
