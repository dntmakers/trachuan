package classify

import (
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

func verifyRequestScope(intent Submission, requests []providerRequestEvidence) error {
	expected := 0
	for i, item := range intent.Items {
		if item.Local {
			continue
		}
		if expected >= len(requests) || requests[expected].CustomID != customID(intent.ID, i) || requests[expected].RequestHash != item.RequestHash {
			return fmt.Errorf("provider create request scope differs from intent")
		}
		expected++
	}
	if expected == 0 || expected != len(requests) {
		return fmt.Errorf("provider create request scope differs from intent")
	}
	return nil
}

func verifyReceipt(intent Submission, saved *batchRecord, responses []batchapi.ResponseCapture) (batchRecord, bool, string, bool, error) {
	var receipt batchRecord
	scope := batchapi.ReceiptIntent{IntentID: intent.ID, AccountFingerprint: intent.AccountFingerprint, CreatedAt: intent.CreatedAt}
	for i, item := range intent.Items {
		if !item.Local {
			scope.CustomIDs = append(scope.CustomIDs, customID(intent.ID, i))
			scope.RequestHashes = append(scope.RequestHashes, item.RequestHash)
		}
	}
	if saved != nil {
		if !validReceipt(intent, *saved) {
			return receipt, false, "", false, fmt.Errorf("invalid retained batch receipt")
		}
		scope.Saved = &batchapi.Receipt{ID: saved.ID, CreatedAt: saved.SubmittedAt}
	}
	result, err := batchapi.VerifyReceipt(scope, responses)
	if err != nil {
		return receipt, false, result.SeenID, result.SuccessfulCreate, err
	}
	if saved != nil {
		return *saved, true, result.SeenID, result.SuccessfulCreate, nil
	}
	found := result.Found
	if found {
		receipt = receiptRecord(result.Receipt.ID, result.Receipt.CreatedAt)
	} else {
		receipt, found = historicalReceipt(scope, responses)
	}
	if found && !validReceipt(intent, receipt) {
		return batchRecord{}, false, result.SeenID, result.SuccessfulCreate, nil
	}
	return receipt, found, result.SeenID, result.SuccessfulCreate, nil
}

func receiptRecord(id string, created time.Time) batchRecord {
	submitted := created.UTC().Truncate(time.Microsecond)
	return batchRecord{ID: id, SubmittedAt: submitted, DeadlineAt: submitted.Add(26 * time.Hour)}
}

func historicalReceipt(scope batchapi.ReceiptIntent, responses []batchapi.ResponseCapture) (batchRecord, bool) {
	var receipt batchRecord
	found := false
	for _, c := range responses {
		if !c.Historical || c.Operation != "create" || c.Status < 200 || c.Status >= 300 {
			continue
		}
		if _, identified, err := batchapi.ObservedBatchIdentity(c.Body); err != nil || !identified {
			continue
		}
		batch, err := batchapi.DecodeBatch(c.Body, true, "")
		if err != nil || batch.CreatedAt.IsZero() || batch.CreatedAt.Before(scope.CreatedAt.Add(-time.Minute)) {
			continue
		}
		candidate := receiptRecord(batch.ID, batch.CreatedAt)
		if found && !receipt.SubmittedAt.Equal(candidate.SubmittedAt) {
			return batchRecord{}, false
		}
		receipt, found = candidate, true
	}
	return receipt, found
}
