package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

type batchFinder struct {
	client discoveryClient
	listed []Batch
	ids    map[string][]string
	budget int64
}

func (f *batchFinder) shows(batch string) bool {
	return slices.ContainsFunc(f.listed, func(b Batch) bool { return b.ID == batch })
}

func (f *batchFinder) matches(ctx context.Context, catalog submissionCatalog, after, before time.Time) ([]string, error) {
	prefix := catalog.SubmissionID + "-"
	var found []string
	for _, b := range f.listed {
		if !b.Ended || b.CreatedAt.Before(after) || b.CreatedAt.After(before) {
			continue
		}
		ids, err := f.resultIDs(ctx, b.ID)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(ids, func(id string) bool { return strings.HasPrefix(id, prefix) }) {
			continue
		}
		if proveMembership(catalog, ids) != nil {
			return nil, fmt.Errorf("provider batch %s carries part of submission %s; operator reconciliation required", b.ID, catalog.SubmissionID)
		}
		found = append(found, b.ID)
	}
	return found, nil
}

func (f *batchFinder) resultIDs(ctx context.Context, batch string) ([]string, error) {
	if ids, ok := f.ids[batch]; ok {
		return ids, nil
	}
	ids, size, err := f.client.BatchResultIDs(ctx, batch, min(discoveryBatchBytes, f.budget))
	f.budget -= size
	if errors.Is(err, errResultsBound) {
		return nil, fmt.Errorf("provider batch %s results exceed the discovery bound; operator reconciliation required", batch)
	}
	if err != nil {
		return nil, safeError(err)
	}
	f.ids[batch] = ids
	return ids, nil
}

func createHint(ctx context.Context, d *Database, submission, captureID string) (string, error) {
	calls, err := d.BatchCalls(ctx, submission)
	if err != nil {
		return "", err
	}
	for _, call := range calls {
		if call.CaptureID != captureID || (call.Disposition != "applied" && call.Disposition != "unusable") {
			continue
		}
		c, readErr := batchapi.ReadResponseCapture(d.root, filepath.Join(batchCaptureDir, captureID+".json"), batchapi.OCRCaptures)
		if readErr != nil {
			return "", readErr
		}
		if c.SHA256 != call.CaptureSHA256 {
			return "", fmt.Errorf("OCR batch capture %s differs from its recorded digest", captureID)
		}
		if c.Status < 200 || c.Status >= 300 {
			return "", nil
		}
		observed, _, identityErr := batchapi.ObservedBatchIdentity(c.Body)
		if identityErr != nil {
			return "", nil
		}
		return observed, nil
	}
	return "", nil
}

func (r *Runner) candidateCapture(ctx context.Context, d *Database, client responseClient, submission, candidate, account string) (batchapi.ResponseCapture, error) {
	calls, err := d.BatchCalls(ctx, submission)
	if err != nil {
		return batchapi.ResponseCapture{}, err
	}
	for _, call := range calls {
		if call.Operation != "get" || call.Disposition != "pending" {
			continue
		}
		if r.scan != nil && r.scan.Submissions[submission] != nil {
			for _, ref := range r.scan.Submissions[submission].Pending {
				if ref.CaptureID == call.CaptureID {
					return readPending(d, ref)
				}
			}
		}
		return batchapi.ResponseCapture{}, fmt.Errorf("pending OCR batch call %s has no discovered capture", call.CaptureID)
	}
	call, sequence, err := d.AllocateGetCall(ctx, d.contract, submission)
	if err != nil {
		return batchapi.ResponseCapture{}, err
	}
	raw, callErr := client.GetResponse(ctx, candidate)
	if refusedCall(callErr) {
		return batchapi.ResponseCapture{}, callErr
	}
	c := batchapi.CaptureFromResponse(submission, call, "get", account, raw)
	c.ProviderJobID, c.GetSequence = candidate, sequence
	published, err := batchapi.PublishResponseCapture(d.root, batchCaptureDir, c, batchapi.OCRCaptures)
	if errors.Is(err, batchapi.ErrCaptureTooLarge) {
		return batchapi.ResponseCapture{}, errors.Join(err, d.CloseBatchCall(ctx, d.contract, call, "interrupted", "", "capture_too_large"))
	}
	if err != nil {
		return batchapi.ResponseCapture{}, &captureWriteError{err}
	}
	return published, nil
}
