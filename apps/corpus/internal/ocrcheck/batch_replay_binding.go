package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

type BindingOutcome struct {
	Disposition string
	Reason      string
	Receipt     batchapi.Receipt
}

func (d *Database) BeginBinding(ctx context.Context, w ContractWriter, submission, candidate, account string) (BatchReplay, error) {
	if candidate == "" {
		return BatchReplay{}, fmt.Errorf("OCR batch binding needs a candidate")
	}
	if _, found, err := d.BatchReplay(ctx, submission); err != nil {
		return BatchReplay{}, err
	} else if !found {
		if _, err = d.AdoptBatchReplay(ctx, w, submission, account); err != nil {
			return BatchReplay{}, err
		}
	}
	var bound BatchReplay
	err := d.batchReplayTx(ctx, w, submission, func(q *store.Queries, r BatchReplay) error {
		if !r.BindingPending || r.AccountFingerprint != account {
			return fmt.Errorf("OCR batch submission %s cannot bind a candidate for this account", submission)
		}
		if r.CreateCaptureID != "" {
			call, err := q.LockOCRCheckBatchCall(ctx, r.CreateCaptureID)
			if err != nil || call.Disposition == "pending" {
				return errors.Join(fmt.Errorf("OCR batch submission %s has an open Create call", submission), err)
			}
		}
		if err := checkClaims(ctx, q, candidate, submission); err != nil {
			return err
		}
		switch r.CandidateJobID {
		case candidate:
		case "":
			n, err := q.SetOCRCheckBatchCandidate(ctx, store.SetOCRCheckBatchCandidateParams{CandidateJobID: candidate, SubmissionID: submission})
			if err = journalChanged(n, err); err != nil {
				return err
			}
			r.CandidateJobID = candidate
		default:
			return fmt.Errorf("OCR batch submission %s already binds candidate %s", submission, r.CandidateJobID)
		}
		bound = r
		return nil
	})
	return bound, err
}

func (d *Database) ApplyCandidateGet(ctx context.Context, w ContractWriter, c batchapi.ResponseCapture, results []string, now time.Time) (BindingOutcome, error) {
	var outcome BindingOutcome
	err := d.batchReplayTx(ctx, w, c.IntentID, func(q *store.Queries, r BatchReplay) error {
		var slot GetOutcome
		candidate := r.CandidateJobID
		if !r.BindingPending {
			candidate = r.ProviderJobID
		}
		done, err := lockGetSlot(ctx, q, r, c, candidate, &slot)
		if err != nil || done {
			outcome = BindingOutcome{Disposition: slot.Disposition, Reason: slot.Reason}
			return err
		}
		if !r.BindingPending || candidate == "" {
			return fmt.Errorf("OCR batch submission %s has no candidate to bind", r.SubmissionID)
		}
		status, reason := decodeSnapshot(c, candidate)
		if reason == "" && status != "ended" {
			reason = "binding_pending"
		}
		if reason != "" {
			outcome = BindingOutcome{Disposition: "unusable", Reason: reason}
			return markGetUnusable(ctx, q, r, c, reason)
		}
		if results == nil {
			outcome = BindingOutcome{Disposition: "awaiting_proof"}
			return nil
		}
		catalog, err := submissionCatalogFrom(ctx, q, r.SubmissionID)
		if err != nil {
			return err
		}
		if err = catalog.matches(r); err != nil {
			return err
		}
		if err = proveMembership(catalog, results); err != nil {
			return err
		}
		receipt, err := candidateReceipt(c, candidate, catalog)
		if err != nil {
			return err
		}
		if err = checkClaims(ctx, q, candidate, r.SubmissionID); err != nil {
			return err
		}
		if err = attachMembers(ctx, q, catalog, candidate); err != nil {
			return err
		}
		n, err := q.RecordOCRCheckBatchReceipt(ctx, store.RecordOCRCheckBatchReceiptParams{ProviderJobID: receipt.ID, ProviderCreatedAt: receipt.CreatedAt, ProcessingStatus: receipt.Status, SubmissionID: r.SubmissionID})
		if err = journalChanged(n, err); err != nil {
			return err
		}
		outcome = BindingOutcome{Disposition: "bound", Receipt: receipt}
		return applySnapshot(ctx, q, r, c, status, now)
	})
	if err != nil {
		return BindingOutcome{}, err
	}
	return outcome, nil
}

func checkClaims(ctx context.Context, q *store.Queries, batch, submission string) error {
	if err := q.LockOCRCheckBatchIdentity(ctx, batch); err != nil {
		return fmt.Errorf("lock OCR batch identity: %w", err)
	}
	claims, err := q.ListOCRCheckBatchClaims(ctx, batch)
	if err != nil {
		return fmt.Errorf("read OCR batch claims: %w", err)
	}
	for _, owner := range claims {
		if owner != submission {
			return fmt.Errorf("OCR batch %s belongs to another submission; operator reconciliation required", batch)
		}
	}
	return nil
}

func proveMembership(c submissionCatalog, results []string) error {
	sorted := slices.Clone(results)
	slices.Sort(sorted)
	expected := slices.Clone(c.CustomIDs)
	slices.Sort(expected)
	if !slices.Equal(sorted, expected) {
		return fmt.Errorf("OCR batch results do not prove the membership of submission %s", c.SubmissionID)
	}
	return nil
}

func candidateReceipt(c batchapi.ResponseCapture, candidate string, catalog submissionCatalog) (batchapi.Receipt, error) {
	batch, err := batchapi.DecodeBatch(c.Body, true, candidate)
	if err != nil || batch.CreatedAt.IsZero() || batch.CreatedAt.Before(catalog.createdAt().Add(-time.Minute)) {
		return batchapi.Receipt{}, errors.Join(fmt.Errorf("OCR batch candidate %s has no valid creation time", candidate), err)
	}
	return batchapi.Receipt{ID: candidate, CreatedAt: batch.CreatedAt.UTC().Truncate(time.Microsecond), Status: string(batch.ProcessingStatus)}, nil
}
