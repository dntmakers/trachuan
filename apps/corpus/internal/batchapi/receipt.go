package batchapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type Receipt struct {
	ID        string
	CreatedAt time.Time
	Status    string
}

type ReceiptIntent struct {
	IntentID           string
	CustomIDs          []string
	RequestHashes      []string
	AccountFingerprint string
	CreatedAt          time.Time
	Saved              *Receipt
}

type ReceiptResult struct {
	Receipt          Receipt
	Found            bool
	SeenID           string
	SuccessfulCreate bool
}

func VerifyReceipt(intent ReceiptIntent, captures []ResponseCapture) (ReceiptResult, error) {
	var result ReceiptResult
	weakID := ""
	ambiguousTime := false
	if intent.Saved != nil {
		if !intent.validReceipt(*intent.Saved) {
			return result, fmt.Errorf("invalid retained batch receipt")
		}
		result.Receipt, result.Found, result.SeenID = *intent.Saved, true, intent.Saved.ID
	}
	for _, c := range captures {
		if c.IntentID != intent.IntentID {
			return result, fmt.Errorf("provider response belongs to another intent")
		}
		if c.Operation != "create" {
			continue
		}
		if (!c.Historical || c.AccountFingerprint != "") && (c.AccountFingerprint != intent.AccountFingerprint || !lowerHexID(intent.AccountFingerprint, 16)) {
			return result, fmt.Errorf("provider create account differs from intent")
		}
		if err := intent.verifyScope(c.Requests); err != nil {
			return result, err
		}
		if c.Status < 200 || c.Status >= 300 {
			continue
		}
		result.SuccessfulCreate = true
		observed, identified, err := ObservedBatchIdentity(c.Body)
		if err != nil {
			return result, err
		}
		if !identified {
			if weakID == "" {
				weakID = observed
			}
			continue
		}
		if result.SeenID != "" && result.SeenID != observed {
			return result, fmt.Errorf("conflicting provider batch identities")
		}
		result.SeenID = observed
		if c.Historical || !c.ReadComplete || intent.Saved != nil || ambiguousTime {
			continue
		}
		batch, err := DecodeBatch(c.Body, true, "")
		if err != nil || batch.CreatedAt.IsZero() {
			continue
		}
		candidate := Receipt{ID: batch.ID, CreatedAt: batch.CreatedAt.UTC().Truncate(time.Microsecond), Status: string(batch.ProcessingStatus)}
		if !intent.validReceipt(candidate) {
			continue
		}
		if result.Found && !result.Receipt.CreatedAt.Equal(candidate.CreatedAt) {
			result.Receipt, result.Found, ambiguousTime = Receipt{}, false, true
			continue
		}
		result.Receipt, result.Found = candidate, true
	}
	if result.SeenID == "" {
		result.SeenID = weakID
	}
	return result, nil
}

func (i ReceiptIntent) validReceipt(r Receipt) bool {
	return r.ID != "" && !r.CreatedAt.IsZero() && !r.CreatedAt.Before(i.CreatedAt.Add(-time.Minute))
}

func (i ReceiptIntent) verifyScope(requests []CapturedRequest) error {
	if len(i.CustomIDs) == 0 || len(requests) != len(i.CustomIDs) || (i.RequestHashes != nil && len(i.RequestHashes) != len(i.CustomIDs)) {
		return fmt.Errorf("provider create request scope differs from intent")
	}
	for n, r := range requests {
		hash := ""
		if i.RequestHashes != nil {
			hash = i.RequestHashes[n]
		}
		if r.CustomID != i.CustomIDs[n] || r.RequestHash != hash {
			return fmt.Errorf("provider create request scope differs from intent")
		}
	}
	return nil
}

func RegisterBatchOwner(owners map[string]string, batch, owner string) error {
	if previous, exists := owners[batch]; exists && previous != owner {
		return fmt.Errorf("provider batch identity belongs to multiple submissions")
	}
	owners[batch] = owner
	return nil
}

func ObservedBatchIdentity(raw []byte) (string, bool, error) {
	if !json.Valid(raw) {
		return "", false, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return "", false, nil
	}
	ids := map[string]bool{}
	canonical := ""
	hasStatus, hasBatchType, hasError := false, false, false
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return "", false, err
		}
		key, ok := token.(string)
		if !ok {
			return "", false, fmt.Errorf("invalid provider response field")
		}
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return "", false, err
		}
		text, _ := evidenceString(value)
		switch {
		case strings.EqualFold(key, "id"):
			if text != "" {
				ids[text] = true
				if key == "id" {
					canonical = text
				}
			}
		case strings.EqualFold(key, "type"):
			hasBatchType = hasBatchType || (key == "type" && text == "message_batch")
			hasError = hasError || text == "error" || (key == "type" && text != "" && text != "message_batch")
		case strings.EqualFold(key, "error"):
			hasError = hasError || string(bytes.TrimSpace(value)) != "null"
		case key == "processing_status":
			hasStatus = hasStatus || KnownProcessingStatus(text)
		}
	}
	if hasError {
		return "", false, nil
	}
	if len(ids) > 1 {
		return "", false, fmt.Errorf("contradictory provider batch identities")
	}
	return canonical, canonical != "" && (hasBatchType || hasStatus), nil
}
