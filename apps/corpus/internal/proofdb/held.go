//go:build frameworksproof

package proofdb

import (
	"context"
	"errors"
	"os"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	frameworkproof "danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

var errHeldLock = frameworkproof.WithCode(frameworkproof.CodeInternal, errors.New("invalid held proof lock"))

func AcquireHeld(ctx context.Context, work, proof string, cfg stagebuild.Config, lock *os.File) (*Session, error) {
	return acquire(ctx, cfg, func() (*journal, error) {
		return openJournalWithLock(work, proof, func(proofDir *os.File) (int, error) { return shareProofLock(proofDir, lock) }, (*os.File).Sync)
	})
}

func shareProofLock(proofDir, held *os.File) (int, error) {
	var want, named unix.Stat_t
	if unix.Fstat(int(held.Fd()), &want) != nil {
		return -1, errHeldLock
	}
	fd, err := openProofLock(proofDir, 0)
	if errors.Is(err, releaseverify.ErrUnsafePath) {
		return -1, err
	}
	if err != nil {
		return -1, errHeldLock
	}
	err = unix.Fstat(fd, &named)
	if closeErr := unix.Close(fd); err != nil || closeErr != nil || named.Dev != want.Dev || named.Ino != want.Ino {
		return -1, errHeldLock
	}
	if err = unix.Flock(int(held.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return -1, err
		}
		return -1, errHeldLock
	}
	shared, err := unix.FcntlInt(held.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return -1, errHeldLock
	}
	return shared, nil
}
