package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func storeFailureEvidence(t *testing.T, l *ledger, id string, input, output int64) {
	t.Helper()
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	attempt, ok := attempts[id]
	if !ok {
		t.Fatal("missing attempt")
	}
	evidence := checkEvidence{Version: 1, Attempt: id, CheckKey: attempt.record.CheckKey, InputDigest: attempt.record.InputDigest, Usage: ClaudeUsage{Input: input, Output: output, Final: true}, Failure: "checker_error"}
	data, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	digest := hashLine(data)
	if testErr := l.append(ledgerRecord{Kind: "evidence", ID: id, At: attempt.record.At, Evidence: digest}); testErr != nil {
		t.Fatal(testErr)
	}
	published, err := persistCheckEvidence(l, attempt.record, evidence)
	if err != nil || published != digest {
		t.Fatalf("evidence publish error=%v", err)
	}
}

func TestLedger_RefusesInPlaceCorruptionBeforeDebit(t *testing.T) {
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
	path := filepath.Join(work, "ocr", "ledger.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[1] = 'x'
	if testErr := os.WriteFile(path, data, 0600); testErr != nil {
		t.Fatal(testErr)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	identity := pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
	if _, testErr := l.begin("vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, identity); testErr == nil {
		t.Fatal("accepted in-place ledger corruption")
	}
}

func TestLedger_RefusesReplacedManagedDirectory(t *testing.T) {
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
	if testErr := os.Rename(managed, managed+"-old"); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.Mkdir(managed, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	identity := pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
	if _, testErr := l.begin("vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, identity); testErr == nil {
		t.Fatal("accepted replaced managed directory")
	}
}

func TestCheckerLedger_ReleasesReservationWhenUnsent(t *testing.T) {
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
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	receipt, err := makeCountReceipt(l, cap, pages, fakeCheckerKey(digest), 123)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(context.Context, []Page) ([]byte, ClaudeUsage, error) {
		return nil, ClaudeUsage{}, errors.New("synthetic preflight failure")
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, fakeCheckerKey(digest), "checker", digest, 4_640_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted failed preflight")
	}
	if _, testErr := l.begin("claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr != nil {
		t.Fatalf("unsent reservation not released: %v", testErr)
	}
}

func TestLedger_RefusesReplacedFileBeforeDebit(t *testing.T) {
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
	path := filepath.Join(work, "ocr", "ledger.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if testErr := os.Rename(path, path+".old"); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(path, data, 0600); testErr != nil {
		t.Fatal(testErr)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id := pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
	if _, testErr := l.begin("vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, id); testErr == nil {
		t.Fatal("accepted replaced ledger")
	}
}

func TestCheckerLedger_ReconcilesUsageOnResultError(t *testing.T) {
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "6.00"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, fakeCheckerKey(digest), 123)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if testErr := recordSend(ctx, "preflight", "checker", digest, now, true); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := recordSend(ctx, "checker", "checker", digest, now, true); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		markDelivery(ctx, "checker")
		return []byte("synthetic-secret-raw"), ClaudeUsage{Input: 250_000, Output: 10_000, Final: true}, errors.New("synthetic-secret-error")
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, fakeCheckerKey(digest), "checker", digest, 6_000_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted rejected result")
	}
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 {
		t.Fatalf("attempts=%d", len(attempts))
	}
	for _, attempt := range attempts {
		if !attempt.finished || attempt.cost != 1_200_000 {
			t.Fatalf("incorrect reconciled cost %+v", attempt)
		}
		raw, err := os.ReadFile(filepath.Join(work, "ocr", "calls", attempt.record.ID+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("synthetic-secret")) {
			t.Fatal("stored unvalidated provider output")
		}
	}
	if _, testErr := l.begin("claude", cap, "checker", digest, now, 6_000_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr != nil {
		t.Fatal(testErr)
	}
}

func TestLedger_RecordsUnderestimatedUsage(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(root, "managed")
	work := filepath.Join(root, "work")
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	id, err := l.begin("claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"})
	if err != nil {
		t.Fatal(err)
	}
	if testErr := recordSend(withLedgerScope(context.Background(), l, cap, id), "preflight", "checker", digest, now, true); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := recordSend(withLedgerScope(context.Background(), l, cap, id), "checker", "checker", digest, now, true); testErr != nil {
		t.Fatal(testErr)
	}
	storeFailureEvidence(t, l, id, 1_000_001, 32_000)
	if testErr := l.complete(id, 1_000_001, 32_000, now); testErr == nil {
		t.Fatal("underestimated usage accepted")
	}
	attempts, err := replayLedger(l.records)
	if err != nil || !attempts[id].finished || attempts[id].cost != 4_640_004 {
		t.Fatalf("underestimated usage was not reconciled: %v", err)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if _, testErr := l.begin("claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("underestimated cost was not retained")
	}
}

func TestLedger_ReconciliationAndCapRaise(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(root, "managed")
	work := filepath.Join(root, "work")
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	id, err := l.begin("claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"})
	if err != nil {
		t.Fatal(err)
	}
	if testErr := recordSend(withLedgerScope(context.Background(), l, cap, id), "preflight", "checker", digest, now, true); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := recordSend(withLedgerScope(context.Background(), l, cap, id), "checker", "checker", digest, now, true); testErr != nil {
		t.Fatal(testErr)
	}
	storeFailureEvidence(t, l, id, 250_000, 10_000)
	if testErr := l.complete(id, 250_000, 10_000, now); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := l.begin("claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("exceeded cumulative cap")
	}
	cap.ClaudeUSD = "6.00"
	cap.ApprovedOn = "2026-12-01"
	if _, testErr := l.begin("claude", cap, "checker", digest, now, 6_000_000, pageIdentity{CheckKey: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
}

func TestLedger_RejectsDamagedHistoryAndCopiedRoot(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(root, "managed")
	work := filepath.Join(root, "work")
	other := filepath.Join(root, "other")
	for _, p := range []string{managed, work, other} {
		if testErr := os.Mkdir(p, 0700); testErr != nil {
			t.Fatal(testErr)
		}
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if testErr := initializeLedger(managed, work, now); testErr != nil {
		t.Fatal(testErr)
	}
	source := filepath.Join(work, "ocr", "ledger.jsonl")
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if testErr := os.Mkdir(filepath.Join(other, "ocr"), 0700); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(filepath.Join(other, "ocr", "ledger.jsonl"), data, 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := openLedger(managed, other); testErr == nil {
		t.Fatal("accepted copied ledger")
	}
	if testErr := os.WriteFile(source, append(data, []byte("{broken}\n")...), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := openLedger(managed, work); testErr == nil {
		t.Fatal("accepted damaged history")
	}
}
