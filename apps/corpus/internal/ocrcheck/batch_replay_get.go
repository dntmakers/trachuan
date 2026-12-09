package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type GetOutcome struct {
	Disposition      string
	Reason           string
	ProcessingStatus string
	Sequence         int64
}

func (d *Database) PublishGetCapture(ctx context.Context, w ContractWriter, submission, captureID string, sequence int64, account, batch string, raw batchapi.RawResponse, now time.Time) (GetOutcome, error) {
	c := batchapi.CaptureFromResponse(submission, captureID, "get", account, raw)
	c.ProviderJobID, c.GetSequence = batch, sequence
	published, err := batchapi.PublishResponseCapture(d.root, batchCaptureDir, c, batchapi.OCRCaptures)
	if errors.Is(err, batchapi.ErrCaptureTooLarge) {
		outcome := GetOutcome{Disposition: "interrupted", Reason: "capture_too_large", Sequence: sequence}
		return outcome, errors.Join(err, d.CloseBatchCall(ctx, w, captureID, "interrupted", "", outcome.Reason))
	}
	if err != nil {
		return GetOutcome{}, &captureWriteError{err}
	}
	return d.ApplyGetCapture(ctx, w, published, now)
}

func (d *Database) ApplyGetCapture(ctx context.Context, w ContractWriter, c batchapi.ResponseCapture, now time.Time) (GetOutcome, error) {
	var outcome GetOutcome
	var unusable bool
	err := d.batchReplayTx(ctx, w, c.IntentID, func(q *store.Queries, r BatchReplay) error {
		if r.BindingPending {
			return fmt.Errorf("OCR batch submission %s has no receipt; its Get needs candidate binding", r.SubmissionID)
		}
		done, err := lockGetSlot(ctx, q, r, c, r.ProviderJobID, &outcome)
		if err != nil || done {
			return err
		}
		snapshot, reason := decodeSnapshot(c, r.ProviderJobID)
		if reason != "" {
			unusable = true
			outcome = GetOutcome{Disposition: "unusable", Reason: reason, Sequence: c.GetSequence}
			return markGetUnusable(ctx, q, r, c, reason)
		}
		outcome = GetOutcome{Disposition: "applied", ProcessingStatus: snapshot, Sequence: c.GetSequence}
		return applySnapshot(ctx, q, r, c, snapshot, now)
	})
	if err != nil {
		return GetOutcome{}, err
	}
	if unusable {
		return outcome, fmt.Errorf("OCR batch Get %d for submission %s was unusable: %s", c.GetSequence, c.IntentID, outcome.Reason)
	}
	return outcome, nil
}

func lockGetSlot(ctx context.Context, q *store.Queries, r BatchReplay, c batchapi.ResponseCapture, batch string, outcome *GetOutcome) (bool, error) {
	if c.Historical || c.Operation != "get" || c.SHA256 == "" || c.ProviderJobID != batch || c.AccountFingerprint != r.AccountFingerprint {
		return false, fmt.Errorf("OCR batch Get capture %s does not match submission %s", c.CaptureID, r.SubmissionID)
	}
	call, err := q.LockOCRCheckBatchCall(ctx, c.CaptureID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("OCR batch capture %s has no allocated call", c.CaptureID)
	}
	if err != nil {
		return false, fmt.Errorf("lock OCR batch call: %w", err)
	}
	if call.SubmissionID != r.SubmissionID || call.Operation != "get" || call.GetSequence == nil || *call.GetSequence != c.GetSequence {
		return false, fmt.Errorf("OCR batch capture %s is not Get %d of submission %s", c.CaptureID, c.GetSequence, r.SubmissionID)
	}
	switch call.Disposition {
	case "applied", "unusable":
		if text(call.CaptureSha256) != c.SHA256 {
			return false, fmt.Errorf("OCR batch capture %s differs from its recorded digest", c.CaptureID)
		}
		*outcome = GetOutcome{Disposition: call.Disposition, Reason: call.Reason, ProcessingStatus: r.ProcessingStatus, Sequence: c.GetSequence}
		return true, nil
	case "interrupted":
		return false, fmt.Errorf("OCR batch capture %s appeared for an interrupted call", c.CaptureID)
	}
	if c.GetSequence != r.LastProcessedGet+1 {
		return false, fmt.Errorf("OCR batch Get %d of submission %s is out of order", c.GetSequence, r.SubmissionID)
	}
	return false, nil
}

func decodeSnapshot(c batchapi.ResponseCapture, batch string) (string, string) {
	switch {
	case c.Status == 0:
		return "", "no_response"
	case !c.ReadComplete:
		return "", "incomplete"
	case c.Status < 200 || c.Status >= 300:
		return "", "not_successful"
	}
	decoded, err := batchapi.DecodeBatch(c.Body, true, batch)
	if err != nil {
		return "", "malformed"
	}
	return string(decoded.ProcessingStatus), ""
}

func markGetUnusable(ctx context.Context, q *store.Queries, r BatchReplay, c batchapi.ResponseCapture, reason string) error {
	n, err := q.MarkOCRCheckBatchCallUnusable(ctx, store.MarkOCRCheckBatchCallUnusableParams{CaptureSha256: c.SHA256, Reason: reason, CaptureID: c.CaptureID})
	if err = journalChanged(n, err); err != nil {
		return err
	}
	n, err = q.AdvanceOCRCheckBatchProcessed(ctx, store.AdvanceOCRCheckBatchProcessedParams{GetSequence: c.GetSequence, SubmissionID: r.SubmissionID})
	return journalChanged(n, err)
}

func applySnapshot(ctx context.Context, q *store.Queries, r BatchReplay, c batchapi.ResponseCapture, status string, now time.Time) error {
	n, err := q.MarkOCRCheckBatchCallApplied(ctx, store.MarkOCRCheckBatchCallAppliedParams{CaptureSha256: c.SHA256, AppliedAt: now, CaptureID: c.CaptureID})
	if err = journalChanged(n, err); err != nil {
		return err
	}
	n, err = q.AdvanceOCRCheckBatchSnapshot(ctx, store.AdvanceOCRCheckBatchSnapshotParams{ProcessingStatus: status, GetSequence: c.GetSequence, SubmissionID: r.SubmissionID})
	if err = journalChanged(n, err); err != nil {
		return fmt.Errorf("advance OCR batch snapshot: %w", err)
	}
	return nil
}
