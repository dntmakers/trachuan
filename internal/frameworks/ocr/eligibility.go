package ocr

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/internal/pdftext"
)

type Eligibility struct {
	Eligible  bool
	PageCount int
	Reason    string
}

func CheckEligibility(ctx context.Context, pdf []byte, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error)) (Eligibility, error) {
	if err := ctx.Err(); err != nil {
		return Eligibility{}, err
	}
	pages, err := layout(ctx, pdf)
	if ctx.Err() != nil {
		return Eligibility{}, ctx.Err()
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Eligibility{}, fmt.Errorf("extract PDF: %w", err)
		}
		if errors.Is(err, pdftext.ErrConfiguration) {
			return Eligibility{}, fmt.Errorf("establish PDF runtime: %w", err)
		}
		return Eligibility{Reason: "PDF extraction failed"}, nil
	}
	n, err := count(ctx, pdf)
	if ctx.Err() != nil {
		return Eligibility{}, ctx.Err()
	}
	if err != nil {
		return Eligibility{}, fmt.Errorf("count PDF pages: %w", err)
	}
	if n <= 0 || len(pages) != n {
		return Eligibility{Reason: "PDF page count mismatch"}, nil
	}
	for _, page := range pages {
		if !utf8.ValidString(page) {
			return Eligibility{Reason: "invalid PDF extraction output"}, nil
		}
		if strings.TrimSpace(page) != "" {
			return Eligibility{Reason: "PDF has a text layer"}, nil
		}
	}
	return Eligibility{Eligible: true, PageCount: n}, nil
}
