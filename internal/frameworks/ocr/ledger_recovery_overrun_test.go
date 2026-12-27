package ocr

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLedgerOpen_ReconcilesOverrunWithoutBlockingOpen(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	l := receiptTestLedger(t)
	managed, work := l.lock.path, l.work
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := strings.Repeat("b", 64)
	key := fakeCheckerKey(digest)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	keyDigest, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := withLedgerScope(context.Background(), l, cap, id)
	if testErr := testPaidSend(ctx, "checker", "checker", digest, now); testErr != nil {
		t.Fatal(testErr)
	}
	usage := ClaudeUsage{Input: 1_000_001, Output: 32_000, Final: true}
	if _, testErr := saveCheckEvidence(l, id, key, receipt, pages, usage, nil, "checker_error", now); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	reopened, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	attempts, err := reopened.attempts()
	if err != nil {
		t.Fatal(err)
	}
	if attempts[id].state != stateOverrun || attempts[id].cost != 4_640_004 {
		t.Fatal("overrun was not reconciled at full cost")
	}
}
