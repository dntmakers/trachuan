package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCheckerRetry_StoredFailureRequiresRetryFlag(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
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
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "20.00"}
	terms := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(terms)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		calls++
		if testErr := testRecordPreflight(ctx, "checker", terms, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := testPaidSend(ctx, "checker", "checker", terms, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		markDelivery(ctx, "checker")
		return nil, ClaudeUsage{Input: 1, Output: 1, Final: true}, errors.New("synthetic failure")
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", terms, 20_000_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted failed result")
	}
	var id string
	for _, record := range l.records {
		if record.Kind == "claude" {
			id = record.ID
		}
	}
	if testErr := l.abandon(id, now); testErr == nil {
		t.Fatal("abandoned published response")
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", terms, 20_000_000, false, func() time.Time { return now }, provider); testErr == nil || calls != 1 {
		t.Fatalf("ordinary retry calls=%d error=%v", calls, testErr)
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", terms, 20_000_000, true, func() time.Time { return now }, provider); testErr == nil || calls != 2 {
		t.Fatalf("explicit retry calls=%d error=%v", calls, testErr)
	}
	other := key
	other.VisionManifest = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	otherReceipt, err := makeCountReceipt(l, cap, pages, other, 123)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, otherReceipt, other, "checker", terms, 20_000_000, false, func() time.Time { return now }, provider); testErr == nil || calls != 3 {
		t.Fatalf("other bundle calls=%d error=%v", calls, testErr)
	}
}

func TestCheckerRetry_UnsentFailureCanRetryNormally(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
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
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(terms)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	provider := func(context.Context, []Page) ([]byte, ClaudeUsage, error) {
		calls++
		return nil, ClaudeUsage{}, errors.New("synthetic preflight failure")
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", terms, 4_640_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted unsent failure")
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", terms, 4_640_000, false, func() time.Time { return now }, provider); testErr == nil || calls != 2 {
		t.Fatalf("ordinary retry calls=%d error=%v", calls, testErr)
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", terms, 4_640_000, false, func() time.Time { return now }, provider); testErr == nil || calls != 3 {
		t.Fatalf("second ordinary retry calls=%d error=%v", calls, testErr)
	}
}
