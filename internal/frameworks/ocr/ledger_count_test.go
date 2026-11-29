package ocr

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCheckerLedger_RejectsChangedSnapshot(t *testing.T) {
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
	provider := func(ctx context.Context, p []Page) ([]byte, ClaudeUsage, error) {
		if testErr := testRecordPreflight(ctx, "checker", terms, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := testPaidSend(ctx, "checker", "checker", terms, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		markDelivery(ctx, "checker")
		p[0].Text = "changed"
		return testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`), ClaudeUsage{Input: 1, Output: 1, Final: true}, nil
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", terms, 4_640_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted changed checker snapshot")
	}
}

func TestCountReceipt_RefusesDifferentCheckerKey(t *testing.T) {
	l := receiptTestLedger(t)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	key := fakeCheckerKey("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	other := key
	other.Recipe = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	_, _, err = runChecker(context.Background(), l, cap, pages, receipt, other, "terms", other.Terms, 4_640_000, false, time.Now, func(context.Context, []Page) ([]byte, ClaudeUsage, error) {
		t.Fatal("provider called")
		return nil, ClaudeUsage{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "count does not match") {
		t.Fatalf("error=%v", err)
	}
}

func TestCountReceipt_RejectsUnloggedCount(t *testing.T) {
	l := receiptTestLedger(t)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	_, err := runCount(context.Background(), l, cap, pages, fakeCheckerKey("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"), false, time.Now, func(context.Context, []Page) (int64, error) { return 123, nil })
	if err == nil {
		t.Fatal("accepted count without audited HTTP sends")
	}
}

func TestCountReceipt_RefusesChangedPages(t *testing.T) {
	l := receiptTestLedger(t)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	pages := []Page{{Image: []byte("invented"), Text: "first"}}
	receipt, err := makeCountReceipt(l, cap, pages, fakeCheckerKey("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"), 123)
	if err != nil {
		t.Fatal(err)
	}
	pages[0].Text = "changed"
	called := false
	_, _, err = runChecker(context.Background(), l, cap, pages, receipt, fakeCheckerKey("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"), "terms", "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", 4_640_000, false, time.Now, func(context.Context, []Page) ([]byte, ClaudeUsage, error) {
		called = true
		return nil, ClaudeUsage{}, nil
	})
	if err == nil || called {
		t.Fatal("accepted changed page after counting")
	}
}

func receiptTestLedger(t *testing.T) *ledger {
	t.Helper()
	requireOCRFS(t)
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
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func requireOCRFS(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
}

func TestCountReceipt_RefusesOtherCheckerUnresolvedInput(t *testing.T) {
	l := receiptTestLedger(t)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("b", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	key := fakeCheckerKey(strings.Repeat("c", 64))
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	debit := syntheticOpenAIDebit(t)
	debit.Kind, debit.ID, debit.At = "openai", strings.Repeat("1", 32), now.Format(time.RFC3339Nano)
	debit.Code, debit.Version, debit.PDF = cap.Code, cap.Version, cap.SourceSHA256
	debit.TermsID, debit.TermsDigest = openAITermsID, key.Terms
	debit.InputDigest = hashReceipt(receipt)
	ctx := withCheckerScope(context.Background(), l, cap, "", debit.CheckKey, debit.InputDigest)
	if err = recordSend(ctx, "preflight", openAITermsID, key.Terms, now, true); err != nil {
		t.Fatal(err)
	}
	if err = recordPreflightOK(ctx, now, true); err != nil {
		t.Fatal(err)
	}
	debit.PreflightID = ctx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID
	if err = l.append(debit); err != nil {
		t.Fatal(err)
	}
	called := false
	_, err = runCount(context.Background(), l, cap, pages, key, false, func() time.Time { return now }, func(context.Context, []Page) (int64, error) { called = true; return 123, nil })
	if err == nil || called {
		t.Fatalf("count called=%v error=%v", called, err)
	}
}
