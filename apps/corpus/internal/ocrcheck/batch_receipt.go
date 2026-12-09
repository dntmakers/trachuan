package ocrcheck

import (
	"encoding/json"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

func verifyCreateReceipt(c submissionCatalog, r BatchReplay, captures []batchapi.ResponseCapture) (batchapi.ReceiptResult, error) {
	intent := batchapi.ReceiptIntent{IntentID: c.SubmissionID, CustomIDs: c.CustomIDs, AccountFingerprint: r.AccountFingerprint, CreatedAt: c.createdAt()}
	if r.ProviderJobID != "" {
		intent.Saved = &batchapi.Receipt{ID: r.ProviderJobID, CreatedAt: r.ProviderCreatedAt, Status: r.ProcessingStatus}
	}
	return batchapi.VerifyReceipt(intent, captures)
}

func (c submissionCatalog) createdAt() time.Time {
	var earliest time.Time
	for _, m := range c.Members {
		if earliest.IsZero() || m.CreatedAt.Before(earliest) {
			earliest = m.CreatedAt
		}
	}
	return earliest
}

func provenRejection(c batchapi.ResponseCapture) (string, bool) {
	if !c.ReadComplete || c.Status < 400 || c.Status >= 500 || c.Status == 408 || c.RequestID == "" {
		return "", false
	}
	fields, err := batchapi.DecodeEvidenceObject(c.Body, "type", "error", "request_id")
	if err != nil || !onlyFields(fields, "type", "error", "request_id") || string(fields["type"]) != `"error"` {
		return "", false
	}
	if id, present := fields["request_id"]; present {
		var value string
		if json.Unmarshal(id, &value) != nil || value != c.RequestID {
			return "", false
		}
	}
	nested, err := batchapi.DecodeEvidenceObject(fields["error"], "type", "message", "details")
	if err != nil || !onlyFields(nested, "type", "message", "details") {
		return "", false
	}
	var kind string
	if len(nested["type"]) == 0 || nested["type"][0] != '"' || json.Unmarshal(nested["type"], &kind) != nil || kind == "" {
		return "", false
	}
	return providerErrorType(string(c.Body)), true
}

func onlyFields(fields map[string]json.RawMessage, allowed ...string) bool {
	for name := range fields {
		known := false
		for _, a := range allowed {
			known = known || name == a
		}
		if !known {
			return false
		}
	}
	return true
}
