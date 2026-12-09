package batchapi

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

func DecodeBatch(raw []byte, requireStatus bool, expected string) (anthropic.MessageBatch, error) {
	var batch anthropic.MessageBatch
	fields, err := DecodeEvidenceObject(raw, "id", "created_at", "processing_status", "request_counts", "type", "error")
	if err != nil {
		return batch, fmt.Errorf("invalid provider batch: %w", err)
	}
	if value := fields["error"]; len(value) > 0 && string(value) != "null" {
		return batch, fmt.Errorf("provider response is an error envelope")
	}
	if value := fields["type"]; len(value) > 0 && string(value) != "null" {
		if kind, ok := evidenceString(value); !ok || kind != "message_batch" {
			return batch, fmt.Errorf("invalid provider batch type")
		}
	}
	if id, ok := evidenceString(fields["id"]); !ok || id == "" || (expected != "" && id != expected) {
		return batch, fmt.Errorf("invalid provider batch identity")
	}
	status := ""
	if value := fields["processing_status"]; len(value) > 0 && string(value) != "null" {
		var ok bool
		if status, ok = evidenceString(value); !ok {
			return batch, fmt.Errorf("invalid provider batch status")
		}
	}
	if requireStatus && !KnownProcessingStatus(status) {
		return batch, fmt.Errorf("invalid provider batch status")
	}
	if value := fields["created_at"]; len(value) > 0 && string(value) != "null" {
		var created time.Time
		if json.Unmarshal(value, &created) != nil {
			return batch, fmt.Errorf("invalid provider batch creation time")
		}
	}
	if value := fields["request_counts"]; value != nil {
		if err = validateRequestCounts(value); err != nil {
			return batch, err
		}
	}
	if err = json.Unmarshal(raw, &batch); err != nil {
		return batch, fmt.Errorf("decode provider batch: %w", err)
	}
	return batch, nil
}

func KnownProcessingStatus(status string) bool {
	return status == "in_progress" || status == "canceling" || status == "ended"
}

func validateRequestCounts(raw json.RawMessage) error {
	fields, err := DecodeEvidenceObject(raw, "processing", "succeeded", "errored", "canceled", "expired")
	if err != nil {
		return fmt.Errorf("invalid batch request counts: %w", err)
	}
	for _, name := range []string{"processing", "succeeded", "errored", "canceled", "expired"} {
		if value, found := fields[name]; found {
			if _, ok := TokenInteger(value, 0); !ok {
				return fmt.Errorf("invalid batch request count")
			}
		}
	}
	return nil
}

func evidenceString(raw json.RawMessage) (string, bool) {
	var value string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}
