package build

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func (o RunOptions) openRunLock(work, rel string) (string, *os.File, error) {
	if o.heldLock != nil {
		return o.heldLock(work, rel)
	}
	base, lock, err := OpenRelease(work, rel, true)
	if err != nil {
		return "", nil, err
	}
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = lock.Close()
		return "", nil, o.lockFailure(err)
	}
	return base, lock, nil
}

func (o RunOptions) lockFailure(err error) error {
	if o.classifyFailure != nil && errors.Is(err, unix.EWOULDBLOCK) {
		return o.classifyFailure("locked", err)
	}
	return hide("release locked", err)
}

func (o RunOptions) stepFailure(step string, err error) error {
	if o.classifyFailure != nil {
		return o.classifyFailure(step, err)
	}
	return fmt.Errorf("%s: %w", step, err)
}
