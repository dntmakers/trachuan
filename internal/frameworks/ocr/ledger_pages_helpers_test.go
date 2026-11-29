package ocr

import (
	"context"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func runVision(ctx context.Context, l *ledger, cap registry.OCRCap, maxRequests int, termsID, termsDigest, bundle string, images [][]byte, clock func() time.Time, provider func(context.Context, []byte) (string, error), retryFailed ...bool) ([]string, error) {
	if l.registry == nil {
		l.registry = testCapRegistry(cap)
	}
	return runVisionSource(ctx, l, cap, maxRequests, termsID, termsDigest, bundle, memoryVisionPages(images), clock, provider, retryFailed...)
}
