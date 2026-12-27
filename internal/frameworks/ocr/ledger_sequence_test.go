package ocr

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

func pageSequenceFixture(t *testing.T) (*ledger, ledgerRecord, time.Time) {
	t.Helper()
	l, id, now := cancellationFixture(t)
	t.Cleanup(func() { _ = l.Close() })
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	require.NoError(t, testPaidSend(withLedgerScope(context.Background(), l, cap, id), "vision", "invented", terms, now))
	attempts, err := l.attempts()
	require.NoError(t, err)
	return l, attempts[id].record, now
}

func TestLedgerSequence_PageCompletesAfterCancellation(t *testing.T) {
	l, attempt, now := pageSequenceFixture(t)
	before, err := l.file.Stat()
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.ctx = ctx
	original := syncFile
	syncFile = func(f *os.File) error {
		if f == l.file {
			info, statErr := f.Stat()
			if statErr == nil && info.Size() > before.Size() {
				cancel()
			}
		}
		return original(f)
	}
	defer func() { syncFile = original }()
	require.NoError(t, savePage(l, attempt, "invented reading", now))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	attempts, err := l.attempts()
	require.NoError(t, err)
	require.True(t, attempts[attempt.ID].finished)
	text, err := readPage(l.work, attempts[attempt.ID].reading, attempt)
	require.NoError(t, err)
	require.Equal(t, "invented reading", text)
}

func TestLedgerSequence_CheckerCompletesAfterCancellation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cache int64
	}{
		{name: "priced"},
		{name: "unpriced", cache: 1},
	} {
		t.Run(tc.name, func(t *testing.T) { testCheckerSequence(t, tc.cache) })
	}
}

func testCheckerSequence(t *testing.T, cache int64) {
	t.Helper()
	l := receiptTestLedger(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(terms)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.ctx = ctx
	original := syncFile
	syncFile = func(f *os.File) error {
		if f == l.file {
			data, readErr := os.ReadFile(filepath.Join(l.work, "ocr", "ledger.jsonl"))
			if readErr == nil && bytes.Contains(data, []byte(`"kind":"evidence"`)) {
				cancel()
			}
		}
		return original(f)
	}
	defer func() { syncFile = original }()
	provider := func(scope context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if sendErr := testRecordPreflight(scope, "terms", terms, now); sendErr != nil {
			return nil, ClaudeUsage{}, sendErr
		}
		if sendErr := testPaidSend(scope, "checker", "terms", terms, now); sendErr != nil {
			return nil, ClaudeUsage{}, sendErr
		}
		markDelivery(scope, "checker")
		return testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`), ClaudeUsage{Input: 123, Output: 45, CacheCreation: cache, Final: true}, nil
	}
	_, _, err = runChecker(context.Background(), l, cap, pages, receipt, key, "terms", terms, 4_640_000, false, func() time.Time { return now }, provider)
	if cache != 0 {
		require.ErrorContains(t, err, "unexpected checker cache usage")
	} else {
		require.NoError(t, err)
	}
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	attempts, err := l.attempts()
	require.NoError(t, err)
	for _, attempt := range attempts {
		require.True(t, attempt.finished)
	}
}

func TestLedgerSequence_CancelBeforeCheckerWritesNothing(t *testing.T) {
	l := receiptTestLedger(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	key := fakeCheckerKey(terms)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.ctx = ctx
	before := 0
	provider := func(scope context.Context, _ []Page) ([]byte, ClaudeUsage, error) {
		if sendErr := testRecordPreflight(scope, "terms", terms, now); sendErr != nil {
			return nil, ClaudeUsage{}, sendErr
		}
		if sendErr := testPaidSend(scope, "checker", "terms", terms, now); sendErr != nil {
			return nil, ClaudeUsage{}, sendErr
		}
		markDelivery(scope, "checker")
		before = len(l.records)
		cancel()
		return testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`), ClaudeUsage{Input: 123, Output: 45, Final: true}, nil
	}
	_, _, err = runChecker(context.Background(), l, cap, pages, receipt, key, "terms", terms, 4_640_000, false, func() time.Time { return now }, provider)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, before, len(l.records))
	_, err = os.Stat(filepath.Join(l.work, "ocr", "calls"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLedgerSequence_RecoveryCompletesAfterCancellation(t *testing.T) {
	l, _, now := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	first := filepath.Join(l.lock.path, ".ocr-state-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	second := filepath.Join(l.lock.path, ".ocr-state-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	require.NoError(t, os.WriteFile(first, []byte("first"), 0600))
	require.NoError(t, os.WriteFile(second, []byte("second"), 0600))
	plan, err := l.classifyRecovery(now, false)
	require.NoError(t, err)
	defer plan.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.ctx = ctx
	original := syncDirectory
	syncDirectory = func(f *os.File) error {
		if f == l.lock.dir {
			cancel()
		}
		return original(f)
	}
	defer func() { syncDirectory = original }()
	require.NoError(t, l.applyRecovery(plan))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	_, err = os.Stat(first)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(second)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLedgerSequence_RecoveryRecordsCompleteAfterCancellation(t *testing.T) {
	l, firstID, now := cancellationFixture(t)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	terms := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	require.NoError(t, testPaidSend(withLedgerScope(context.Background(), l, cap, firstID), "vision", "invented", terms, now))
	secondID, err := testBegin(l, "vision", cap, "invented", terms, now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 2, Image: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"})
	require.NoError(t, err)
	require.NoError(t, testPaidSend(withLedgerScope(context.Background(), l, cap, secondID), "vision", "invented", terms, now))
	managed, work := l.lock.path, l.work
	require.NoError(t, l.Close())
	l, err = openLedgerAt(managed, work, now)
	require.NoError(t, err)
	defer func() { _ = l.Close() }()
	plan, err := l.classifyRecovery(now.Add(11*time.Minute), true)
	require.NoError(t, err)
	defer plan.close()
	require.Len(t, plan.uncertain, 2)
	before, err := l.file.Stat()
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.ctx = ctx
	original := syncFile
	syncFile = func(f *os.File) error {
		if f == l.file {
			info, statErr := f.Stat()
			if statErr == nil && info.Size() > before.Size() {
				cancel()
			}
		}
		return original(f)
	}
	defer func() { syncFile = original }()
	require.NoError(t, l.applyRecovery(plan))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	attempts, err := l.attempts()
	require.NoError(t, err)
	require.True(t, attempts[firstID].uncertain)
	require.True(t, attempts[secondID].uncertain)
}

func TestLedgerSequence_AbandonCompletesAfterCancellation(t *testing.T) {
	l, id, now := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	path := filepath.Join(l.lock.path, ".ocr-state-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	require.NoError(t, os.WriteFile(path, []byte("invented"), 0600))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := syncDirectory
	syncDirectory = func(f *os.File) error {
		if f == l.lock.dir {
			cancel()
		}
		return original(f)
	}
	defer func() { syncDirectory = original }()
	require.NoError(t, l.abandonContext(ctx, id, now))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	attempts, err := l.attempts()
	require.NoError(t, err)
	require.True(t, attempts[id].abandoned)
}

func TestLedgerSequence_AbandonRecordsCompleteAfterCancellation(t *testing.T) {
	l, id, now := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	before, err := l.file.Stat()
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := syncFile
	syncFile = func(f *os.File) error {
		if f == l.file {
			info, statErr := f.Stat()
			if statErr == nil && info.Size() > before.Size() {
				cancel()
			}
		}
		return original(f)
	}
	defer func() { syncFile = original }()
	require.NoError(t, l.abandonContext(ctx, id, now.Add(11*time.Minute)))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.GreaterOrEqual(t, len(l.records), 2)
	require.Equal(t, "uncertain", l.records[len(l.records)-2].Kind)
	require.Equal(t, "abandon", l.records[len(l.records)-1].Kind)
}

func TestLedgerSequence_CancelBeforePageWritesNothing(t *testing.T) {
	t.Parallel()
	l, attempt, now := pageSequenceFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l.ctx = ctx
	before, err := os.ReadFile(filepath.Join(l.work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	require.ErrorIs(t, savePage(l, attempt, "invented reading", now), context.Canceled)
	after, err := os.ReadFile(filepath.Join(l.work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	require.Equal(t, before, after)
	_, err = os.Stat(filepath.Join(l.work, "ocr", "pages"))
	require.ErrorIs(t, err, os.ErrNotExist)
}
