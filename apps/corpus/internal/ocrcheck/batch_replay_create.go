package ocrcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type CreateOutcome struct {
	Disposition string
	Reason      string
	Receipt     batchapi.Receipt
}

func (d *Database) ApplyCreateCapture(ctx context.Context, w ContractWriter, c batchapi.ResponseCapture, now time.Time) (CreateOutcome, error) {
	if c.Historical || c.Operation != "create" || c.SHA256 == "" {
		return CreateOutcome{}, fmt.Errorf("OCR Create replay needs a published version-2 Create capture")
	}
	var outcome CreateOutcome
	err := d.batchReplayTx(ctx, w, c.IntentID, func(q *store.Queries, r BatchReplay) error {
		call, err := q.LockOCRCheckBatchCall(ctx, c.CaptureID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("OCR batch capture %s has no allocated call", c.CaptureID)
		}
		if err != nil {
			return fmt.Errorf("lock OCR batch call: %w", err)
		}
		if call.SubmissionID != r.SubmissionID || call.Operation != "create" || r.CreateCaptureID != c.CaptureID {
			return fmt.Errorf("OCR batch capture %s is not the Create call of submission %s", c.CaptureID, r.SubmissionID)
		}
		switch call.Disposition {
		case "applied", "unusable":
			if text(call.CaptureSha256) != c.SHA256 {
				return fmt.Errorf("OCR batch capture %s differs from its recorded digest", c.CaptureID)
			}
			outcome = CreateOutcome{Disposition: call.Disposition, Reason: call.Reason, Receipt: batchapi.Receipt{ID: r.ProviderJobID, CreatedAt: r.ProviderCreatedAt, Status: r.ProcessingStatus}}
			return nil
		case "interrupted":
			return fmt.Errorf("OCR batch capture %s appeared for an interrupted call", c.CaptureID)
		}
		catalog, err := submissionCatalogFrom(ctx, q, r.SubmissionID)
		if err != nil {
			return err
		}
		if err = catalog.matches(r); err != nil {
			return err
		}
		if c.AccountFingerprint != r.AccountFingerprint || !slices.Equal(capturedIDs(c), catalog.CustomIDs) {
			return fmt.Errorf("OCR Create capture %s differs from its frozen account or membership", c.CaptureID)
		}
		if _, _, identityErr := batchapi.ObservedBatchIdentity(c.Body); identityErr != nil && c.Status >= 200 && c.Status < 300 {
			outcome = CreateOutcome{Disposition: "unusable", Reason: "ambiguous_identity"}
			n, markErr := q.MarkOCRCheckBatchCallUnusable(ctx, store.MarkOCRCheckBatchCallUnusableParams{CaptureSha256: c.SHA256, Reason: outcome.Reason, CaptureID: c.CaptureID})
			return journalChanged(n, markErr)
		}
		result, err := verifyCreateReceipt(catalog, r, []batchapi.ResponseCapture{c})
		if err != nil {
			return fmt.Errorf("verify OCR Create receipt %s: %w", c.CaptureID, err)
		}
		if result.Found {
			outcome = CreateOutcome{Disposition: "applied", Receipt: result.Receipt}
			return attachReceipt(ctx, q, catalog, r, c, result.Receipt, now)
		}
		if kind, rejected := provenRejection(c); rejected {
			outcome = CreateOutcome{Disposition: "rejected"}
			return rejectMembers(ctx, q, catalog, c, kind, now)
		}
		outcome = CreateOutcome{Disposition: "unusable", Reason: unusableCreateReason(c)}
		n, err := q.MarkOCRCheckBatchCallUnusable(ctx, store.MarkOCRCheckBatchCallUnusableParams{CaptureSha256: c.SHA256, Reason: outcome.Reason, CaptureID: c.CaptureID})
		return journalChanged(n, err)
	})
	if err != nil {
		return CreateOutcome{}, err
	}
	return outcome, nil
}

func attachReceipt(ctx context.Context, q *store.Queries, catalog submissionCatalog, r BatchReplay, c batchapi.ResponseCapture, receipt batchapi.Receipt, now time.Time) error {
	if err := checkClaims(ctx, q, receipt.ID, r.SubmissionID); err != nil {
		return err
	}
	if err := attachMembers(ctx, q, catalog, receipt.ID); err != nil {
		return err
	}
	if r.BindingPending {
		n, err := q.RecordOCRCheckBatchReceipt(ctx, store.RecordOCRCheckBatchReceiptParams{ProviderJobID: receipt.ID, ProviderCreatedAt: receipt.CreatedAt, ProcessingStatus: receipt.Status, SubmissionID: r.SubmissionID})
		if err = journalChanged(n, err); err != nil {
			return err
		}
	}
	n, err := q.MarkOCRCheckBatchCallApplied(ctx, store.MarkOCRCheckBatchCallAppliedParams{CaptureSha256: c.SHA256, AppliedAt: now, CaptureID: c.CaptureID})
	return journalChanged(n, err)
}

func attachMembers(ctx context.Context, q *store.Queries, catalog submissionCatalog, batch string) error {
	for _, m := range catalog.Members {
		switch m.State {
		case "preparing", "uncertain":
		case "submitted", "complete", "failed":
			if m.BatchID != batch {
				return fmt.Errorf("OCR attempt %d conflicts with batch receipt %s; operator reconciliation required", m.ID, batch)
			}
		default:
			return fmt.Errorf("OCR attempt %d is %s but batch receipt %s exists; operator reconciliation required", m.ID, m.State, batch)
		}
	}
	if _, err := q.MarkOCRCheckAttemptsSubmitted(ctx, store.MarkOCRCheckAttemptsSubmittedParams{SubmissionID: catalog.SubmissionID, BatchID: &batch}); err != nil {
		return fmt.Errorf("attach OCR batch receipt: %w", err)
	}
	return nil
}

func rejectMembers(ctx context.Context, q *store.Queries, catalog submissionCatalog, c batchapi.ResponseCapture, kind string, now time.Time) error {
	for _, m := range catalog.Members {
		if m.State != "preparing" && m.State != "uncertain" {
			return fmt.Errorf("OCR attempt %d is %s but its Create was rejected; operator reconciliation required", m.ID, m.State)
		}
		u := Usage{APIErrorType: kind, APIStatus: c.Status, RequestID: c.RequestID, ErrorClass: "http_status"}.withReservation(m.Usage)
		u.Final = true
		data, err := json.Marshal(u)
		if err != nil {
			return fmt.Errorf("encode rejected OCR usage: %w", err)
		}
		n, err := q.FailOCRCheckBatchMember(ctx, store.FailOCRCheckBatchMemberParams{ID: m.ID, Reason: "api_error", Usage: data})
		if err = changed(n, err); err != nil {
			return err
		}
	}
	n, err := q.MarkOCRCheckBatchCallApplied(ctx, store.MarkOCRCheckBatchCallAppliedParams{CaptureSha256: c.SHA256, AppliedAt: now, CaptureID: c.CaptureID})
	return journalChanged(n, err)
}

func unusableCreateReason(c batchapi.ResponseCapture) string {
	switch {
	case c.Status == 0:
		return "no_response"
	case !c.ReadComplete:
		return "incomplete"
	case c.Status >= 200 && c.Status < 300:
		return "no_receipt"
	}
	return "not_rejected"
}
