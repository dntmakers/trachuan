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

func TestLedgerInit_ConcurrentPublisherLoser(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, cancelLoser := range []bool{true, false} {
		t.Run(map[bool]string{true: "cancelled", false: "winner completes"}[cancelLoser], func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
			require.NoError(t, os.Mkdir(managed, 0700))
			require.NoError(t, os.Mkdir(work, 0700))
			winnerTemp, loserTemp := make(chan struct{}), make(chan struct{})
			winnerRelease, loserRelease := make(chan struct{}), make(chan struct{})
			winnerLocked, loserWaiting, finishWinner := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var releaseWinner, releaseLoser, releaseFinish sync.Once
			originalSync, originalFlock, originalRename := syncFile, flockLedger, renamePublished
			winnerDone, loserDone := make(chan error, 1), make(chan error, 1)
			ctx, cancel := context.WithCancel(context.Background())
			winnerStarted, loserStarted, winnerConsumed, loserConsumed := false, false, false, false
			defer func() {
				cancel()
				releaseWinner.Do(func() { close(winnerRelease) })
				releaseLoser.Do(func() { close(loserRelease) })
				releaseFinish.Do(func() { close(finishWinner) })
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
				syncFile, flockLedger, renamePublished = originalSync, originalFlock, originalRename
			}()
			var temps atomic.Int32
			var waiting atomic.Bool
			syncFile = func(f *os.File) error {
				if f.Name() == "OCR temporary state" {
					switch temps.Add(1) {
					case 1:
						close(winnerTemp)
						<-winnerRelease
					case 2:
						close(loserTemp)
						<-loserRelease
					}
				}
				return originalSync(f)
			}
			renamePublished = func(dir int, from, to string, replace bool) error {
				err := originalRename(dir, from, to, replace)
				if err == nil && to == "lock" {
					close(winnerLocked)
					<-finishWinner
				}
				return err
			}
			flockLedger = func(fd, flags int) error {
				err := originalFlock(fd, flags)
				if (errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN)) && waiting.CompareAndSwap(false, true) {
					close(loserWaiting)
				}
				return err
			}
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			winnerStarted = true
			go func() { winnerDone <- initializeLedgerContext(context.Background(), managed, work, now) }()
			awaitInitEvent(t, winnerTemp)
			loserStarted = true
			go func() { loserDone <- initializeLedgerContext(ctx, managed, work, now) }()
			awaitInitEvent(t, loserTemp)
			releaseWinner.Do(func() { close(winnerRelease) })
			awaitInitEvent(t, winnerLocked)
			releaseLoser.Do(func() { close(loserRelease) })
			awaitInitEvent(t, loserWaiting)
			if cancelLoser {
				cancel()
				select {
				case err := <-loserDone:
					loserConsumed = true
					require.ErrorIs(t, err, context.Canceled)
				case <-testwait.Context(t, context.Background()).Done():
					t.Fatal("loser did not cancel while winner held lock")
				}
			}
			releaseFinish.Do(func() { close(finishWinner) })
			select {
			case err := <-winnerDone:
				winnerConsumed = true
				require.NoError(t, err)
			case <-testwait.Context(t, context.Background()).Done():
				t.Fatal("winner did not finish")
			}
			if !cancelLoser {
				select {
				case err := <-loserDone:
					loserConsumed = true
					require.Error(t, err)
				case <-testwait.Context(t, context.Background()).Done():
					t.Fatal("loser did not refuse initialized state")
				}
			}
		})
	}
}

func awaitInitEvent(t *testing.T, event <-chan struct{}) {
	t.Helper()
	select {
	case <-event:
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("initialization event missing")
	}
}
