package ocr

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestDebitLimits_ApplyEachLimitToItsProvider(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, kind := range []string{"checker_pages", "vision_usd"} {
		t.Run(kind, func(t *testing.T) {
			l := receiptTestLedger(t)
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 3, ClaudeUSD: "20.00"}
			digest, bundle := strings.Repeat("b", 64), strings.Repeat("c", 64)
			image := []byte("invented")
			pages := []Page{{Image: image, Text: "invented"}}
			key := fakeCheckerKey(digest)
			receipt, err := makeCountReceipt(l, cap, pages, key, 123)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if kind == "checker_pages" {
				for page := 1; page <= 2; page++ {
					id, err := testBegin(l, "vision", cap, "terms", digest, now, 20_000_000, pageIdentity{Bundle: bundle, Page: page, Image: hashLine(image)})
					if err != nil {
						t.Fatal(err)
					}
					if err := l.abandon(id, now); err != nil {
						t.Fatal(err)
					}
				}
				ctx = withDebitLimits(ctx, 1, 20_000_000)
			} else {
				keyDigest, err := key.digest()
				if err != nil {
					t.Fatal(err)
				}
				id, err := testBegin(l, "claude", cap, "terms", digest, now, 20_000_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)})
				if err != nil {
					t.Fatal(err)
				}
				if err := l.abandon(id, now); err != nil {
					t.Fatal(err)
				}
				ctx = withDebitLimits(ctx, 3, 1_000_000)
			}
			before := 0
			for _, r := range l.records {
				if r.Kind == "vision" || r.Kind == "claude" {
					before++
				}
			}
			var debitErr error
			if kind == "checker_pages" {
				_, _, debitErr = runChecker(ctx, l, cap, pages, receipt, key, "terms", digest, 20_000_000, false, func() time.Time { return now }, func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
					if err := testRecordPreflight(ctx, "terms", digest, now); err != nil {
						return nil, ClaudeUsage{}, err
					}
					if err := testPaidSend(ctx, "checker", "terms", digest, now); err != nil {
						return nil, ClaudeUsage{}, err
					}
					return nil, ClaudeUsage{}, errors.New("invented")
				})
			} else {
				_, debitErr = runVision(ctx, l, cap, 3, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, func(ctx context.Context, _ []byte) (string, error) {
					if err := recordSend(ctx, "oauth", "", "", now, true); err != nil {
						return "", err
					}
					if err := testPaidSend(ctx, "vision", "terms", digest, now); err != nil {
						return "", err
					}
					return "", errors.New("invented")
				})
			}
			if debitErr == nil || !strings.Contains(debitErr.Error(), "not sent") {
				t.Fatalf("unexpected debit error: %v", debitErr)
			}
			after := 0
			for _, r := range l.records {
				if r.Kind == "vision" || r.Kind == "claude" {
					after++
				}
			}
			if after != before+1 {
				t.Fatal("other provider's limit blocked the debit")
			}
		})
	}
}
