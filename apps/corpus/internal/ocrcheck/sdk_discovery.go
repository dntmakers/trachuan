package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"github.com/anthropics/anthropic-sdk-go/v2"
)

const (
	discoveryPages      = 50
	discoveryBatchBytes = int64(64 << 20)
	discoveryRunBytes   = int64(256 << 20)
)

var (
	errListingBound = errors.New("the provider batch listing exceeds the discovery bound")
	errListingOrder = errors.New("the provider batch listing is not newest first")
	errListingDone  = errors.New("the provider batch listing reached the window start")
	errResultsBound = errors.New("the provider batch results exceed the discovery bound")
)

func (s *SDKClient) ListBatchesBounded(ctx context.Context, after, before time.Time, maxPages int) ([]Batch, error) {
	if err := s.check(ctx, false); err != nil {
		return nil, err
	}
	var batches []Batch
	var previous time.Time
	pages := 0
	err := (batchapi.SDK{Client: s.client}).StreamPagesOfSize(ctx, batchapi.MaxListPageSize, func(page []anthropic.MessageBatch, _ string) error {
		if pages++; pages > maxPages {
			return errListingBound
		}
		for _, b := range page {
			if b.ID == "" || b.CreatedAt.IsZero() || !batchapi.KnownProcessingStatus(string(b.ProcessingStatus)) {
				return fmt.Errorf("invalid provider batch listing item")
			}
			if !previous.IsZero() && b.CreatedAt.After(previous) {
				return errListingOrder
			}
			previous = b.CreatedAt
			if b.CreatedAt.Before(after) {
				return errListingDone
			}
			if !b.CreatedAt.After(before) {
				batches = append(batches, fromBatch(b))
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, errListingDone):
		return batches, nil
	case errors.Is(err, errListingBound), errors.Is(err, errListingOrder):
		return nil, err
	case err != nil:
		return nil, sanitizeSDKError(err)
	}
	return batches, nil
}

func (s *SDKClient) BatchResultIDs(ctx context.Context, id string, maxBytes int64) ([]string, int64, error) {
	if err := s.check(ctx, false); err != nil {
		return nil, 0, err
	}
	var ids []string
	var size int64
	err := (batchapi.SDK{Client: s.client}).StreamResults(ctx, id, func(r batchapi.Result) error {
		if size += int64(len(r.WireJSON)) + 1; size > maxBytes {
			return errResultsBound
		}
		ids = append(ids, r.CustomID)
		return nil
	})
	switch {
	case errors.Is(err, errResultsBound):
		return nil, size, errResultsBound
	case err != nil:
		return nil, size, sanitizeSDKError(err)
	}
	return ids, size, nil
}
