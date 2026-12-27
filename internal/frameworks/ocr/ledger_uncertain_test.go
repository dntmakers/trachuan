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

func TestCheckerLedger_UnexpectedCacheCannotBeAbandoned(t *testing.T) {
	t.Parallel()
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "9.28"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(digest)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if testErr := testRecordPreflight(ctx, "terms", digest, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := testPaidSend(ctx, "checker", "terms", digest, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		markDelivery(ctx, "checker")
		return nil, ClaudeUsage{Input: 1, Output: 1, CacheCreation: 1, Final: true}, nil
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "terms", digest, 9_280_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted unpriced cache usage")
	}
	var id string
	for _, r := range l.records {
		if r.Kind == "claude" {
			id = r.ID
		}
	}
	attempts, replayErr := replayLedger(l.records)
	if replayErr != nil || attempts[id].state != stateUnpriced || attempts[id].cost != claudeReservation {
		t.Fatal("unpriced usage did not reach terminal state")
	}
	if testErr := l.abandon(id, now); testErr == nil {
		t.Fatal("abandoned attempt with unpriced usage")
	}
	if opErr := l.Close(); opErr != nil {
		t.Fatal(opErr)
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	attempts, replayErr = l.attempts()
	if replayErr != nil || attempts[id].state != stateUnpriced || attempts[id].cost != claudeReservation {
		t.Fatal("unpriced terminal state did not survive reopening")
	}
}

func TestCheckerLedger_OverflowUsageIsUnpriced(t *testing.T) {
	t.Parallel()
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "9.28"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(digest)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if testErr := testRecordPreflight(ctx, "terms", digest, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := testPaidSend(ctx, "checker", "terms", digest, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		markDelivery(ctx, "checker")
		return nil, ClaudeUsage{Input: 1<<63 - 1, Output: 1, Final: true}, nil
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "terms", digest, 9_280_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted unpriced cache usage")
	}
	var id string
	for _, r := range l.records {
		if r.Kind == "claude" {
			id = r.ID
		}
	}
	attempts, replayErr := replayLedger(l.records)
	if replayErr != nil || attempts[id].state != stateUnpriced || attempts[id].cost != claudeReservation {
		t.Fatal("unpriced usage did not reach terminal state")
	}
	if testErr := l.abandon(id, now); testErr == nil {
		t.Fatal("abandoned attempt with unpriced usage")
	}
	if opErr := l.Close(); opErr != nil {
		t.Fatal(opErr)
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	attempts, replayErr = l.attempts()
	if replayErr != nil || attempts[id].state != stateUnpriced || attempts[id].cost != claudeReservation {
		t.Fatal("unpriced terminal state did not survive reopening")
	}
}

func TestCheckerLedger_LostAttemptBecomesUncertain(t *testing.T) {
	t.Parallel()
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "9.28"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, fakeCheckerKey(digest), 123)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if testErr := testRecordPreflight(ctx, "terms", digest, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := testPaidSend(ctx, "checker", "terms", digest, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		markDelivery(ctx, "checker")
		return nil, ClaudeUsage{}, errors.New("synthetic lost response")
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, fakeCheckerKey(digest), "terms", digest, 9_280_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted lost response")
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	now = now.Add(11 * time.Minute)
	keyDigest, keyErr := fakeCheckerKey(digest).digest()
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	if _, testErr := testBegin(l, "claude", cap, "terms", digest, now, 9_280_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)}); testErr == nil {
		t.Fatal("resent uncertain attempt")
	}
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for key := range attempts {
		id = key
	}
	if testErr := l.complete(id, 1, 1, now); testErr == nil {
		t.Fatal("reconciled uncertain direct attempt")
	}
	if testErr := l.abandon(id, now); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := testBegin(l, "claude", cap, "terms", digest, now, 9_280_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)}); testErr != nil {
		t.Fatal(testErr)
	}
}
