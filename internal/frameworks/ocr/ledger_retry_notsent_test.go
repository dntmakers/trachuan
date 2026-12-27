package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestRetry_UnsentAttemptDoesNotErasePriorFailure(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, kind := range []string{"vision", "claude"} {
		t.Run(kind, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
			if testErr := os.Mkdir(managed, 0700); testErr != nil {
				t.Fatal(testErr)
			}
			if testErr := os.Mkdir(work, 0700); testErr != nil {
				t.Fatal(testErr)
			}
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			if testErr := initializeLedger(managed, work, now); testErr != nil {
				t.Fatal(testErr)
			}
			l, err := openLedgerAt(managed, work, now)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 3, ClaudeUSD: "20.00"}
			digest, bundle := strings.Repeat("b", 64), strings.Repeat("c", 64)
			image := []byte("invented")
			pages := []Page{{Image: image, Text: "invented"}}
			key := fakeCheckerKey(digest)
			receipt, err := makeCountReceipt(l, cap, pages, key, 123)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			vision := func(ctx context.Context, _ []byte) (string, error) {
				calls++
				if opErr := recordSend(ctx, "oauth", "", "", now, true); opErr != nil {
					return "", opErr
				}
				if calls == 1 {
					if opErr := testPaidSend(ctx, "vision", "terms", digest, now); opErr != nil {
						return "", opErr
					}
					markDelivery(ctx, "vision")
					return "", visionFailure{kind: "provider_error"}
				}
				if opErr := recordSend(ctx, "vision", "terms", digest, now, true); opErr != nil {
					return "", opErr
				}
				return "", errors.New("invented connection failure")
			}
			checker := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
				calls++
				if opErr := testRecordPreflight(ctx, "terms", digest, now); opErr != nil {
					return nil, ClaudeUsage{}, opErr
				}
				if calls == 1 {
					if opErr := testPaidSend(ctx, "checker", "terms", digest, now); opErr != nil {
						return nil, ClaudeUsage{}, opErr
					}
					markDelivery(ctx, "checker")
					return nil, ClaudeUsage{Input: 1, Output: 1, Final: true}, errors.New("invented result failure")
				}
				if opErr := recordSend(ctx, "checker", "terms", digest, now, true); opErr != nil {
					return nil, ClaudeUsage{}, opErr
				}
				return nil, ClaudeUsage{}, errors.New("invented connection failure")
			}
			run := func(retry bool) error {
				if kind == "vision" {
					_, runErr := runVision(context.Background(), l, cap, 3, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, vision, retry)
					return runErr
				}
				_, _, runErr := runChecker(context.Background(), l, cap, pages, receipt, key, "terms", digest, 20_000_000, retry, func() time.Time { return now }, checker)
				return runErr
			}
			if runErr := run(false); runErr == nil || calls != 1 {
				t.Fatal("expected first paid failure")
			}
			if runErr := run(true); runErr == nil || calls != 2 {
				t.Fatalf("expected unsent flagged retry: calls=%d error=%v", calls, runErr)
			}
			if runErr := run(false); runErr == nil || calls != 2 {
				t.Fatalf("unflagged retry allowed in run: calls=%d error=%v", calls, runErr)
			}
			if testErr := l.Close(); testErr != nil {
				t.Fatal(testErr)
			}
			l, err = openLedgerAt(managed, work, now)
			if err != nil {
				t.Fatal(err)
			}
			if runErr := run(false); runErr == nil || calls != 2 {
				t.Fatalf("unflagged retry allowed after reopen: calls=%d error=%v", calls, runErr)
			}
		})
	}
}
