package ocr

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCheckerEvidence_AbandonReconcilesThenRefuses(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(home, "work")
	if testErr := os.Mkdir(work, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if testErr := initLedgerForHome(home, work, now); testErr != nil {
		t.Fatal(testErr)
	}
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(terms)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	keyDigest, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(l, "claude", cap, "checker", terms, now, 4_640_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)})
	if err != nil {
		t.Fatal(err)
	}
	scope := withLedgerScope(context.Background(), l, cap, id)
	if testErr := testPaidSend(scope, "checker", "checker", terms, now); testErr != nil {
		t.Fatal(testErr)
	}
	result, err := validateCheckResponse(testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`), pages)
	if err != nil {
		t.Fatal(err)
	}
	if _, testErr := saveCheckEvidence(l, id, key, receipt, pages, ClaudeUsage{Input: 123, Output: 45, Final: true}, &result, "", now); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := abandonForHome(home, work, id, now); testErr == nil {
		t.Fatal("abandoned published checker evidence")
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	attempts, err := replayLedger(l.records)
	if err != nil || !attempts[id].finished || attempts[id].cost != 1392 {
		t.Fatal("abandon did not reconcile known usage")
	}
}

func TestCheckerEvidence_ExcessUsageRemainsErrorOnResume(t *testing.T) {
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(digest)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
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
		return testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`), ClaudeUsage{Input: 1_000_001, Output: 32_000, Final: true}, nil
	}
	if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", digest, 4_640_000, false, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted excess usage")
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if _, _, found, testErr := resumeChecker(l, cap, key, pages); testErr != nil || found {
		t.Fatal("reused overrun result")
	}
	if testErr := checkRetryPolicy(l, cap, key, pages, false); testErr == nil {
		t.Fatal("overrun retry did not require approval")
	}
}

func TestCheckerEvidence_UnpublishedIntentKeepsReservation(t *testing.T) {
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(digest)
	keyDigest, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: keyDigest, InputDigest: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"})
	if err != nil {
		t.Fatal(err)
	}
	scope := withLedgerScope(context.Background(), l, cap, id)
	if testErr := testPaidSend(scope, "checker", "checker", digest, now); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.append(ledgerRecord{Kind: "evidence", ID: id, At: now.Format(time.RFC3339Nano), Evidence: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}); testErr != nil {
		t.Fatal(testErr)
	}
	plan, err := l.classifyRecovery(now.Add(11*time.Minute), false)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	if len(plan.uncertain) != 0 {
		t.Fatal("anchored Claude attempt became uncertain")
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	attempts, err := replayLedger(l.records)
	if err != nil || attempts[id].finished || attempts[id].cost != claudeReservation {
		t.Fatal("unpublished evidence did not retain reservation")
	}
	if testErr := l.abandon(id, now); testErr != nil {
		t.Fatal(testErr)
	}
	attempts, err = replayLedger(l.records)
	if err != nil || !attempts[id].abandoned || attempts[id].cost != claudeReservation {
		t.Fatal("abandonment lost reserved charge")
	}
}

func TestCheckerEvidence_ResumeAfterStoredResponse(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, stage := range []string{"reconciled", "before-reconciliation"} {
		t.Run(stage, func(t *testing.T) {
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
			cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
			digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
			key := fakeCheckerKey(digest)
			pages := []Page{{Image: []byte("invented"), Text: "invented text"}}
			receipt, err := makeCountReceipt(l, cap, pages, key, 123)
			if err != nil {
				t.Fatal(err)
			}
			payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`
			result, err := validateCheckResponse(testMessage(t, payload), pages)
			if err != nil {
				t.Fatal(err)
			}
			usage := ClaudeUsage{Input: 123, Output: 45, Final: true}
			if stage != "reconciled" {
				keyDigest, keyErr := key.digest()
				if keyErr != nil {
					t.Fatal(keyErr)
				}
				id, beginErr := testBegin(l, "claude", cap, "checker", digest, now, 4_640_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)})
				if beginErr != nil {
					t.Fatal(beginErr)
				}
				scope := withLedgerScope(context.Background(), l, cap, id)
				if testErr := testPaidSend(scope, "checker", "checker", digest, now); testErr != nil {
					t.Fatal(testErr)
				}
				if _, testErr := saveCheckEvidence(l, id, key, receipt, pages, usage, &result, "", now); testErr != nil {
					t.Fatal(testErr)
				}
				if l.records[len(l.records)-1].Kind != "evidence" {
					t.Fatal("durable evidence lacks ledger binding")
				}
			} else {
				calls := 0
				provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
					calls++
					if testErr := testRecordPreflight(ctx, "checker", digest, now); testErr != nil {
						return nil, ClaudeUsage{}, testErr
					}
					if testErr := testPaidSend(ctx, "checker", "checker", digest, now); testErr != nil {
						return nil, ClaudeUsage{}, testErr
					}
					markDelivery(ctx, "checker")
					return testMessage(t, payload), usage, nil
				}
				if _, _, testErr := runChecker(context.Background(), l, cap, pages, receipt, key, "checker", digest, 4_640_000, false, func() time.Time { return now }, provider); testErr != nil || calls != 1 {
					t.Fatalf("calls=%d error=%v", calls, testErr)
				}
			}
			if testErr := l.Close(); testErr != nil {
				t.Fatal(testErr)
			}
			var events *[]string
			if stage == "before-reconciliation" {
				events = traceRecoverySync(t, filepath.Join(work, "ocr", "calls"))
			}
			l, err = openLedgerAt(managed, work, now)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			if events != nil {
				assertRecoveryOrder(t, *events)
			}
			openedAttempts, openErr := replayLedger(l.records)
			if openErr != nil {
				t.Fatal(openErr)
			}
			for id, attempt := range openedAttempts {
				if attempt.record.Kind == "claude" {
					if !attempt.finished || attempt.cost != 1392 {
						t.Fatal("open did not reconcile stored usage")
					}
					if testErr := l.abandon(id, now); testErr == nil {
						t.Fatal("abandoned stored evidence")
					}
				}
			}
			countCalls := 0
			_, countErr := runCount(context.Background(), l, cap, pages, key, false, func() time.Time { return now }, func(context.Context, []Page) (int64, error) { countCalls++; return 123, nil })
			if countErr == nil || countCalls != 0 {
				t.Fatalf("cached response triggered count: calls=%d error=%v", countCalls, countErr)
			}
			cached, cachedUsage, cachedErr := runChecker(context.Background(), l, cap, pages, countReceipt{}, key, "checker", digest, 4_640_000, false, func() time.Time { return now }, nil)
			if cachedErr != nil || len(cached) == 0 || !cachedUsage.Final {
				t.Fatalf("offline resume error=%v", cachedErr)
			}
			data, recovered, found, err := resumeChecker(l, cap, key, pages)
			if err != nil || !found || len(data) == 0 || !recovered.Final || recovered.Input != 123 {
				t.Fatalf("found=%v usage=%+v error=%v", found, recovered, err)
			}
			attempts, err := replayLedger(l.records)
			if err != nil {
				t.Fatal(err)
			}
			var attemptID string
			for _, attempt := range attempts {
				if attempt.record.Kind == "claude" && !attempt.finished {
					t.Fatal("stored response was not reconciled")
				}
				if attempt.record.Kind == "claude" {
					attemptID = attempt.record.ID
				}
			}
			cap.ClaudeUSD = "9.28"
			keyDigest, err := key.digest()
			if err != nil {
				t.Fatal(err)
			}
			identity := pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)}
			if _, testErr := testBegin(l, "claude", cap, "checker", digest, now, 9_280_000, identity); testErr == nil {
				t.Fatal("resent stored response without abandonment")
			}
			if testErr := l.abandon(attemptID, now); testErr == nil {
				t.Fatal("abandoned a stored response")
			}
			if stage == "reconciled" {
				if testErr := l.Close(); testErr != nil {
					t.Fatal(testErr)
				}
				if testErr := os.Remove(filepath.Join(work, "ocr", "calls", attemptID+".json")); testErr != nil {
					t.Fatal(testErr)
				}
				reopened, openErr := openLedgerAt(managed, work, now)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer func() { _ = reopened.Close() }()
				damaged, replayErr := reopened.attempts()
				if replayErr != nil || damaged[attemptID].state != stateDamaged {
					t.Fatal("missing reconciled evidence was not marked damaged")
				}
				if err := reopened.abandon(attemptID, now); err == nil {
					t.Fatal("abandoned damaged attempt")
				}
				calls := 0
				provider := func(ctx context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
					calls++
					if err := testRecordPreflight(ctx, "checker", digest, now); err != nil {
						return nil, ClaudeUsage{}, err
					}
					if err := testPaidSend(ctx, "checker", "checker", digest, now); err != nil {
						return nil, ClaudeUsage{}, err
					}
					markDelivery(ctx, "checker")
					return testMessage(t, payload), usage, nil
				}
				if _, _, err := runChecker(context.Background(), reopened, cap, pages, receipt, key, "checker", digest, 9_280_000, false, func() time.Time { return now }, provider); err == nil || calls != 0 {
					t.Fatal("retried damage without approval")
				}
				if _, _, err := runChecker(context.Background(), reopened, cap, pages, receipt, key, "checker", digest, 9_280_000, true, func() time.Time { return now }, provider); err != nil || calls != 1 {
					t.Fatalf("damage retry: calls=%d error=%v", calls, err)
				}
				found := false
				for _, record := range reopened.records {
					if record.Kind == "supersede" && record.ID == attemptID {
						found = true
					}
				}
				if !found {
					t.Fatal("damage retry lacks supersession")
				}

			}
		})
	}
}
