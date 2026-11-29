package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestLedgerInit_PublishedLockRemainsHeld(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	published, release := make(chan struct{}), make(chan struct{})
	blocked, acquired := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var publishedFlag, sawBlocked, sawAcquired atomic.Bool
	originalRename, originalFlock := renamePublished, flockLedger
	winnerDone, loserDone := make(chan error, 1), make(chan error, 1)
	winnerStarted, loserStarted, winnerConsumed, loserConsumed := false, false, false, false
	defer func() {
		releaseOnce.Do(func() { close(release) })
		if winnerStarted && !winnerConsumed {
			if waitErr := <-winnerDone; waitErr != nil {
				t.Logf("winner cleanup: %v", waitErr)
			}
		}
		if loserStarted && !loserConsumed {
			if waitErr := <-loserDone; waitErr != nil {
				t.Logf("loser cleanup: %v", waitErr)
			}
		}
		renamePublished, flockLedger = originalRename, originalFlock
	}()
	renamePublished = func(dir int, from, to string, replace bool) error {
		err := originalRename(dir, from, to, replace)
		if to == "lock" && err == nil {
			publishedFlag.Store(true)
			close(published)
			<-release
		}
		return err
	}
	flockLedger = func(fd, flags int) error {
		err := originalFlock(fd, flags)
		if publishedFlag.Load() {
			if err == nil && sawAcquired.CompareAndSwap(false, true) {
				close(acquired)
			}
			if (errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN)) && sawBlocked.CompareAndSwap(false, true) {
				close(blocked)
			}
		}
		return err
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	winnerStarted = true
	go func() { winnerDone <- initializeLedgerContext(context.Background(), managed, work, now) }()
	awaitInitEvent(t, published)
	loserStarted = true
	go func() { loserDone <- initializeLedgerContext(context.Background(), managed, work, now) }()
	select {
	case <-blocked:
	case <-acquired:
		t.Fatal("loser acquired a published lock before initialization finished")
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("loser did not try lock")
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case err := <-winnerDone:
		winnerConsumed = true
		require.NoError(t, err)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("winner did not finish")
	}
	select {
	case err := <-loserDone:
		loserConsumed = true
		require.Error(t, err)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("loser did not refuse initialized state")
	}
}

func TestLedgerInit_LeavesTemporaryFileWhenLockUnavailable(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	original := flockLedger
	flockLedger = func(int, int) error { return unix.EWOULDBLOCK }
	defer func() { flockLedger = original }()
	require.Error(t, initializeLedgerContext(context.Background(), managed, work, time.Now()))
	temps, err := filepath.Glob(filepath.Join(managed, ".ocr-state-*"))
	require.NoError(t, err)
	require.Len(t, temps, 1)
	flockLedger = original
	require.NoError(t, initializeLedgerContext(context.Background(), managed, work, time.Now()))
	_, err = os.Lstat(temps[0])
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLedgerInit_CleanupSkipsLockedTemporaryFile(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	require.NoError(t, os.Mkdir(managed, 0700))
	require.NoError(t, os.Mkdir(work, 0700))
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var temps atomic.Int32
	original := syncFile
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	firstStarted, secondStarted, firstConsumed, secondConsumed := false, false, false, false
	defer func() {
		releaseOnce.Do(func() { close(release) })
		if firstStarted && !firstConsumed {
			if waitErr := <-firstDone; waitErr != nil {
				t.Logf("first cleanup: %v", waitErr)
			}
		}
		if secondStarted && !secondConsumed {
			if waitErr := <-secondDone; waitErr != nil {
				t.Logf("second cleanup: %v", waitErr)
			}
		}
		syncFile = original
	}()
	syncFile = func(file *os.File) error {
		if file.Name() == "OCR temporary state" && temps.Add(1) == 1 {
			close(started)
			<-release
		}
		return original(file)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	firstStarted = true
	go func() { firstDone <- initializeLedgerContext(context.Background(), managed, work, now) }()
	awaitInitEvent(t, started)
	tempsBefore, err := filepath.Glob(filepath.Join(managed, ".ocr-state-*"))
	require.NoError(t, err)
	require.Len(t, tempsBefore, 1)
	secondStarted = true
	go func() { secondDone <- initializeLedgerContext(context.Background(), managed, work, now) }()
	select {
	case runErr := <-secondDone:
		secondConsumed = true
		require.NoError(t, runErr)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("second initialization did not finish")
	}
	_, err = os.Stat(tempsBefore[0])
	require.NoError(t, err)
	releaseOnce.Do(func() { close(release) })
	select {
	case runErr := <-firstDone:
		firstConsumed = true
		require.Error(t, runErr)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("first initialization did not refuse")
	}
}
