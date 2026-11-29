package ocr

import (
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestEligibility_Extraction(t *testing.T) {
	tests := []struct {
		name       string
		pages      []string
		count      int
		extractErr error
		want       bool
		wantErr    bool
	}{
		{name: "blank", pages: []string{"", ""}, count: 2, want: true},
		{name: "unicode whitespace", pages: []string{" \n  "}, count: 1, want: true},
		{name: "text", pages: []string{"", "text"}, count: 2},
		{name: "invalid UTF-8", pages: []string{string([]byte{0xff})}, count: 1},
		{name: "mismatch", pages: []string{""}, count: 2},
		{name: "extract failure", extractErr: pdftext.ErrFile, count: 1},
		{name: "storage failure", extractErr: errors.New("storage failure"), count: 1, wantErr: true},
		{name: "runtime failure", extractErr: pdftext.ErrConfiguration, count: 1, wantErr: true},
		{name: "adapter cancellation", extractErr: context.Canceled, count: 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := CheckEligibility(context.Background(), []byte("pdf"), func(context.Context, []byte) (int, error) { return tt.count, nil }, func(context.Context, []byte) ([]string, error) { return tt.pages, tt.extractErr })
			if (err != nil) != tt.wantErr || result.Eligible != tt.want {
				t.Fatalf("got %+v, %v", result, err)
			}
		})
	}
}

func TestEligibility_Cancellation(t *testing.T) {
	for _, stage := range []string{"before", "layout", "count"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if stage == "before" {
				cancel()
			}
			_, err := CheckEligibility(ctx, nil, func(context.Context, []byte) (int, error) {
				if stage == "count" {
					cancel()
				}
				return 1, nil
			}, func(context.Context, []byte) ([]string, error) {
				if stage == "layout" {
					cancel()
				}
				return []string{""}, nil
			})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
