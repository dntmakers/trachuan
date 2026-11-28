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
		if testErr := recordSend(ctx, "preflight", "terms", digest, now, true); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := recordSend(ctx, "checker", "terms", digest, now, true); testErr != nil {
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
	if testErr := l.abandon(id, now); testErr == nil {
		t.Fatal("abandoned attempt with unpriced usage")
	}
}

func TestCheckerLedger_LostAttemptBecomesUncertain(t *testing.T) {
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
		if testErr := recordSend(ctx, "preflight", "terms", digest, now, true); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := recordSend(ctx, "checker", "terms", digest, now, true); testErr != nil {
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
	if _, testErr := l.begin("claude", cap, "terms", digest, now, 9_280_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("resent uncertain attempt")
	}
	if l.records[len(l.records)-1].Kind != "uncertain" {
		t.Fatal("uncertain transition not recorded")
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
	if _, testErr := l.begin("claude", cap, "terms", digest, now, 9_280_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr != nil {
		t.Fatal(testErr)
	}
}
