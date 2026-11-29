package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func cancellationFixture(t *testing.T) (*ledger, string, time.Time) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, initializeLedger(managed, work, now))
	l, err := openLedger(managed, work)
	require.NoError(t, err)
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id, err := testBegin(l, "vision", cap, "invented", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"})
	require.NoError(t, err)
	return l, id, now
}

func TestLedgerCancel_InitBeforeFirstWrite(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = initializeLedgerContext(ctx, managed, work, time.Now())
	require.ErrorIs(t, err, context.Canceled)
	_, err = os.Lstat(filepath.Join(managed, "lock"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func initResumeFixture(t *testing.T) (string, string, time.Time) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, initializeLedger(managed, work, now))
	require.NoError(t, os.Remove(filepath.Join(managed, "work-root.json")))
	return managed, work, now
}

func TestLedgerCancel_InitWaitingForLock(t *testing.T) {
	managed, work, now := initResumeFixture(t)
	held, err := lockLedger(context.Background(), managed, false, "")
	require.NoError(t, err)
	defer func() { _ = held.Close() }()
	attempted := make(chan struct{}, 1)
	original := flockLedger
	flockLedger = func(fd, flags int) error {
		select {
		case attempted <- struct{}{}:
		default:
		}
		return original(fd, flags)
	}
	defer func() { flockLedger = original }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- initializeLedgerContext(ctx, managed, work, now) }()
	select {
	case <-attempted:
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("init did not attempt lock")
	}
	cancel()
	select {
	case lockErr := <-done:
		require.ErrorIs(t, lockErr, context.Canceled)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("init did not cancel")
	}
	_, err = os.Lstat(filepath.Join(managed, "work-root.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLedgerCancel_InitAfterLockBeforeWrite(t *testing.T) {
	managed, work, now := initResumeFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := flockLedger
	flockLedger = func(fd, flags int) error {
		err := original(fd, flags)
		if err == nil {
			cancel()
		}
		return err
	}
	defer func() { flockLedger = original }()
	require.ErrorIs(t, initializeLedgerContext(ctx, managed, work, now), context.Canceled)
	_, err := os.Lstat(filepath.Join(managed, "work-root.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLedgerCancel_TemporaryLockCanRetry(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := syncFile
	syncFile = func(f *os.File) error {
		if f.Name() == "OCR temporary state" {
			cancel()
		}
		return original(f)
	}
	defer func() { syncFile = original }()
	require.ErrorIs(t, initializeLedgerContext(ctx, managed, work, time.Now()), context.Canceled)
	entries, err := os.ReadDir(managed)
	require.NoError(t, err)
	require.Empty(t, entries)
	syncFile = original
	require.NoError(t, initializeLedgerContext(context.Background(), managed, work, time.Now()))
	_, err = os.Stat(filepath.Join(managed, "work-root.json"))
	require.NoError(t, err)
}

func TestLedgerCancel_EmptyManagedDirectoryCanRetry(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(home, 0700))
	work := filepath.Join(home, "work")
	require.NoError(t, os.Mkdir(work, 0700))
	managed, err := managedForHome(home, true)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, initLedgerForHomeContext(ctx, home, work, time.Now()), context.Canceled)
	entries, err := os.ReadDir(managed)
	require.NoError(t, err)
	require.Empty(t, entries)
	require.NoError(t, initLedgerForHomeContext(context.Background(), home, work, time.Now()))
	_, err = os.Stat(filepath.Join(managed, "work-root.json"))
	require.NoError(t, err)
}

func TestLedgerCancel_PublishedLockCompletesInit(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := renamePublished
	renamePublished = func(dir int, from, to string, replace bool) error {
		renameErr := original(dir, from, to, replace)
		if renameErr == nil && to == "lock" {
			cancel()
		}
		return renameErr
	}
	defer func() { renamePublished = original }()
	require.NoError(t, initializeLedgerContext(ctx, managed, work, time.Now()))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	l, err := openLedger(managed, work)
	require.NoError(t, err)
	require.NoError(t, l.Close())
}

func TestLedgerCancel_WaitingForLock(t *testing.T) {
	l, _, _ := cancellationFixture(t)
	managed := l.lock.path
	attempted := make(chan struct{}, 1)
	original := flockLedger
	flockLedger = func(fd, flags int) error {
		if flags&unix.LOCK_NB != 0 {
			select {
			case attempted <- struct{}{}:
			default:
			}
		}
		return original(fd, flags)
	}
	defer func() { flockLedger = original }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		locked, err := lockLedger(ctx, managed, false, "")
		if locked != nil {
			_ = locked.Close()
		}
		done <- err
	}()
	select {
	case <-attempted:
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("lock attempt did not start")
	}
	cancel()
	select {
	case lockErr := <-done:
		require.ErrorIs(t, lockErr, context.Canceled)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("lock attempt did not cancel")
	}
	require.NoError(t, l.Close())
	locked, err := lockLedger(context.Background(), managed, false, "")
	require.NoError(t, err)
	require.NoError(t, locked.Close())
}

func TestLedgerCancel_AfterLockBeforeOpenWrites(t *testing.T) {
	l, _, now := cancellationFixture(t)
	managed, work := l.lock.path, l.work
	require.NoError(t, l.Close())
	before, err := os.ReadFile(filepath.Join(work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := flockLedger
	flockLedger = func(fd, flags int) error {
		lockErr := original(fd, flags)
		if lockErr == nil && flags&unix.LOCK_EX != 0 {
			cancel()
		}
		return lockErr
	}
	defer func() { flockLedger = original }()
	opened, err := openLedgerWithContext(ctx, managed, work, func() time.Time { return now })
	if opened != nil {
		_ = opened.Close()
	}
	require.ErrorIs(t, err, context.Canceled)
	after, err := os.ReadFile(filepath.Join(work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestLedgerCancel_BeforeCheckpointAdvance(t *testing.T) {
	l, _, now := cancellationFixture(t)
	managed, work := l.lock.path, l.work
	genesis, err := json.Marshal(l.records[0])
	require.NoError(t, err)
	require.NoError(t, writeCheckpointAt(l.lock.dir, l.id, 0, hashLine(genesis)))
	checkpoint := filepath.Join(managed, "ledger-checkpoint.json")
	before, err := os.ReadFile(checkpoint)
	require.NoError(t, err)
	require.NoError(t, l.Close())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := syncFile
	count := 0
	syncFile = func(f *os.File) error {
		if f.Name() == "OCR ledger" {
			count++
			if count == 2 {
				cancel()
			}
		}
		return original(f)
	}
	defer func() { syncFile = original }()
	opened, err := openLedgerWithContext(ctx, managed, work, func() time.Time { return now })
	if opened != nil {
		_ = opened.Close()
	}
	require.ErrorIs(t, err, context.Canceled)
	after, err := os.ReadFile(checkpoint)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestLedgerCancel_RecoveryDoesNotRemoveTemp(t *testing.T) {
	l, _, now := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	path := filepath.Join(l.lock.path, ".ocr-state-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	require.NoError(t, os.WriteFile(path, []byte("invented"), 0600))
	plan, err := l.classifyRecovery(now, false)
	require.NoError(t, err)
	defer plan.close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l.ctx = ctx
	require.ErrorIs(t, l.applyRecovery(plan), context.Canceled)
	_, err = os.Stat(path)
	require.NoError(t, err)
}

func TestLedgerCancel_BeforeAbandonWrite(t *testing.T) {
	l, id, now := cancellationFixture(t)
	defer func() { _ = l.Close() }()
	before, err := os.ReadFile(filepath.Join(l.work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = l.abandonContext(ctx, id, now)
	require.True(t, errors.Is(err, context.Canceled))
	after, err := os.ReadFile(filepath.Join(l.work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestLedgerCancel_StartedWriteCompletes(t *testing.T) {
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
	require.NoError(t, l.abandonContext(ctx, id, now))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.NoError(t, l.verifyBeforeCleanup())
}
