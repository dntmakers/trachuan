package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	if _, testErr := testBegin(l, "vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, identity); testErr == nil {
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
	if _, testErr := testBegin(l, "vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, identity); testErr == nil {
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
	if _, testErr := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr != nil {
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
	if _, testErr := testBegin(l, "vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, id); testErr == nil {
		t.Fatal("accepted replaced ledger")
	}
}

func TestCheckerLedger_ReconcilesUsageOnResultError(t *testing.T) {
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "6.00"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, fakeCheckerKey(digest), 123)
	if err != nil {
		t.Fatal(err)
	}
	provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if testErr := testRecordPreflight(ctx, "checker", digest, now); testErr != nil {
			return nil, ClaudeUsage{}, testErr
		}
		if testErr := testPaidSend(ctx, "checker", "checker", digest, now); testErr != nil {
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
	if _, testErr := testBegin(l, "claude", cap, "checker", digest, now, 6_000_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr != nil {
		t.Fatal(testErr)
	}
}

func TestLedger_RecordsUnderestimatedUsage(t *testing.T) {
	t.Parallel()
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
	id, err := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"})
	if err != nil {
		t.Fatal(err)
	}
	if testErr := testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", "checker", digest, now); testErr != nil {
		t.Fatal(testErr)
	}
	storeFailureEvidence(t, l, id, 1_000_001, 32_000)
	if testErr := l.complete(id, 1_000_001, 32_000, now); testErr != nil {
		t.Fatalf("overrun reconciliation failed: %v", testErr)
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
	if _, testErr := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("underestimated cost was not retained")
	}
	cap.ClaudeUSD = "20.00"
	countCalls := 0
	pages := []Page{{Image: []byte("new"), Text: "new"}}
	_, countErr := runCount(context.Background(), l, cap, pages, fakeCheckerKey(digest), false, func() time.Time { return now }, func(context.Context, []Page) (int64, error) { countCalls++; return 1, nil })
	if countErr == nil || countCalls != 0 {
		t.Fatal("count sent after overrun without approval")
	}
	visionID, testErr := testBegin(l, "vision", cap, "terms", digest, now, 10_000_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)})
	if testErr != nil {
		t.Fatalf("Vision stopped after checker overrun: %v", testErr)
	}
	attempts, err = replayLedger(l.records)
	if err != nil || attempts[visionID].record.OverrunApproval != "" {
		t.Fatal("Vision debit bound overrun approval")
	}
	capData, err := capBytes(cap)
	if err != nil {
		t.Fatal(err)
	}
	approvalData, err := json.Marshal(overrunApproval{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Cap: hashLine(capData), Attempt: id})
	if err != nil {
		t.Fatal(err)
	}
	approvalDir := filepath.Join(work, "ocr", "overrun-approvals", hashLine(approvalData))
	if opErr := os.MkdirAll(approvalDir, 0700); opErr != nil {
		t.Fatal(opErr)
	}
	if opErr := os.WriteFile(filepath.Join(approvalDir, "approval.json"), approvalData, 0600); opErr != nil {
		t.Fatal(opErr)
	}
	if opErr := os.WriteFile(filepath.Join(approvalDir, "cap.json"), capData, 0600); opErr != nil {
		t.Fatal(opErr)
	}
	legacy := append([]ledgerRecord(nil), l.records...)
	for i := range legacy {
		if legacy[i].ID == visionID && legacy[i].Kind == "vision" {
			legacy[i].OverrunApproval = hashLine(approvalData)
		}
	}
	if _, replayErr := replayLedger(legacy); replayErr != nil {
		t.Fatalf("legacy Vision replay: %v", replayErr)
	}
	if verifyErr := verifyOverrunRecords(liveApprovalReader(work), legacy); verifyErr != nil {
		t.Fatalf("legacy Vision binding: %v", verifyErr)
	}
	l.registry = testCapRegistry(cap)
	newID, err := testBegin(l, "claude", cap, "checker", digest, now, 20_000_000, pageIdentity{CheckKey: strings.Repeat("1", 64), InputDigest: strings.Repeat("2", 64)})
	if err != nil {
		t.Fatal(err)
	}
	attempts, err = replayLedger(l.records)
	if err != nil || attempts[newID].record.OverrunApproval != hashLine(approvalData) {
		t.Fatal("debit did not bind approval")
	}
	sealed := filepath.Join(root, "sealed")
	sealedApproval := filepath.Join(sealed, "ocr", "overrun-approvals", hashLine(approvalData))
	if err = os.MkdirAll(sealedApproval, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"approval.json": approvalData, "cap.json": capData} {
		if err = os.WriteFile(filepath.Join(sealedApproval, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var frozen []byte
	for _, record := range l.records {
		line, marshalErr := json.Marshal(record)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		frozen = append(append(frozen, line...), '\n')
	}
	if err = os.WriteFile(filepath.Join(sealed, "ocr", "ledger.jsonl"), frozen, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(work, work+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(managed, managed+"-offline"); err != nil {
		_ = os.Rename(work+"-offline", work)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Rename(managed+"-offline", managed)
		_ = os.Rename(work+"-offline", work)
	})
	_, readErr := readSealedLedger(testSealedReader(t, sealed), l.id)
	if readErr != nil {
		_ = os.Rename(work+"-offline", work)
		t.Fatal(readErr)
	}
	if err = os.Rename(sealedApproval, sealedApproval+"-missing"); err != nil {
		_ = os.Rename(work+"-offline", work)
		t.Fatal(err)
	}
	_, missingErr := readSealedLedger(testSealedReader(t, sealed), l.id)
	if err = os.Rename(sealedApproval+"-missing", sealedApproval); err != nil {
		_ = os.Rename(work+"-offline", work)
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(sealedApproval, "approval.json"), []byte("{}"), 0600); err != nil {
		_ = os.Rename(work+"-offline", work)
		t.Fatal(err)
	}
	_, wrongErr := readSealedLedger(testSealedReader(t, sealed), l.id)
	if err = os.Rename(managed+"-offline", managed); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(work+"-offline", work); err != nil {
		t.Fatal(err)
	}
	if missingErr == nil || wrongErr == nil {
		t.Fatal("accepted missing or incorrect sealed approval")
	}
	cap.ClaudeUSD = "21.00"
	l.registry = testCapRegistry(cap)
	identity := pageIdentity{CheckKey: strings.Repeat("3", 64), InputDigest: strings.Repeat("4", 64)}
	if _, beginErr := testBegin(l, "claude", cap, "checker", digest, now, 21_000_000, identity); beginErr == nil || !strings.Contains(beginErr.Error(), "missing current overrun approval") {
		t.Fatalf("stale approval: %v", beginErr)
	}
	stale := cap
	stale.ClaudeUSD = "20.00"
	staleCtx := withCheckerScope(context.Background(), l, stale, "", identity.CheckKey, identity.InputDigest)
	if prepErr := testRecordPreflight(staleCtx, "checker", digest, now); prepErr != nil {
		t.Fatal(prepErr)
	}
	identity.PreflightID = staleCtx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID
	if _, beginErr := l.begin("claude", stale, "checker", digest, now, 20_000_000, identity); beginErr == nil || !strings.Contains(beginErr.Error(), "missing current overrun approval") {
		t.Fatalf("stale caller cap: %v", beginErr)
	}
	lower := cap
	lower.ClaudeUSD = "19.00"
	l.registry = testCapRegistry(lower)
	if _, beginErr := testBegin(l, "claude", lower, "checker", digest, now, 19_000_000, identity); beginErr == nil || !strings.Contains(beginErr.Error(), "missing current overrun approval") {
		t.Fatalf("lower cap approval: %v", beginErr)
	}
	l.registry = testCapRegistry(stale)
	lowerCtx := withCheckerScope(context.Background(), l, lower, "", identity.CheckKey, identity.InputDigest)
	if prepErr := testRecordPreflight(lowerCtx, "checker", digest, now); prepErr != nil {
		t.Fatal(prepErr)
	}
	identity.PreflightID = lowerCtx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID
	lowerID, err := l.begin("claude", lower, "checker", digest, now, 19_000_000, identity)
	if err != nil {
		t.Fatalf("lower caller cap: %v", err)
	}
	attempts, err = replayLedger(l.records)
	if err != nil || attempts[lowerID].record.OverrunApproval != hashLine(approvalData) {
		t.Fatalf("lower caller cap approval binding: %v", err)
	}
	bound, _, err := readOverrunApproval(work, attempts[lowerID].record.OverrunApproval)
	if err != nil || bound.Cap != hashLine(capData) {
		t.Fatalf("lower caller cap registry digest: %v", err)
	}
	if opErr := l.Close(); opErr != nil {
		t.Fatal(opErr)
	}
	if opErr := os.WriteFile(filepath.Join(approvalDir, "cap.json"), []byte("{}"), 0600); opErr != nil {
		t.Fatal(opErr)
	}
	if reopened, err := openLedgerAt(managed, work, now); err == nil {
		_ = reopened.Close()
		t.Fatal("accepted modified bound cap evidence")
	}
}

func TestLedger_ReconciliationAndCapRaise(t *testing.T) {
	t.Parallel()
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
	id, err := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"})
	if err != nil {
		t.Fatal(err)
	}
	if testErr := testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", "checker", digest, now); testErr != nil {
		t.Fatal(testErr)
	}
	storeFailureEvidence(t, l, id, 250_000, 10_000)
	if testErr := l.complete(id, 250_000, 10_000, now); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("exceeded cumulative cap")
	}
	cap.ClaudeUSD = "6.00"
	cap.ApprovedOn = "2026-12-01"
	if _, testErr := testBegin(l, "claude", cap, "checker", digest, now, 6_000_000, pageIdentity{CheckKey: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr != nil {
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
