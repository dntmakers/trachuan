package ocr

import (
	"context"
	"errors"
)

type debitLimitsKey struct{}
type debitLimits struct {
	maxPages int
	maxUSD   int64
}

func withDebitLimits(ctx context.Context, maxPages int, maxUSD int64) context.Context {
	return context.WithValue(ctx, debitLimitsKey{}, debitLimits{maxPages: maxPages, maxUSD: maxUSD})
}

func resolveDebitLimits(ctx context.Context, maxPages int, maxUSD int64) (debitLimits, error) {
	if maxPages <= 0 || maxUSD < 0 {
		return debitLimits{}, errors.New("invalid OCR debit limits")
	}
	result := debitLimits{maxPages: maxPages, maxUSD: maxUSD}
	if requested, ok := ctx.Value(debitLimitsKey{}).(debitLimits); ok {
		if requested.maxPages <= 0 || requested.maxUSD < 0 {
			return debitLimits{}, errors.New("invalid OCR debit limits")
		}
		if requested.maxPages < result.maxPages {
			result.maxPages = requested.maxPages
		}
		if requested.maxUSD < result.maxUSD {
			result.maxUSD = requested.maxUSD
		}
	}
	return result, nil
}
