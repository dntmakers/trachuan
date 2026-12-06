package releasefetch

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

type OutputUnsettledError struct {
	Cleaned bool
	err     error
}

func (e *OutputUnsettledError) Error() string {
	state := "cleanup incomplete, a directory may remain at the output path and must be removed before retrying"
	if e.Cleaned {
		state = "cleanup completed"
	}
	text := "output directory published but not durable or withdrawn, " + state
	if e.err != nil {
		text += ": " + e.err.Error()
	}
	return text
}

func (e *OutputUnsettledError) Unwrap() error { return e.err }

func unlinkManifest(fd int) error {
	if err := unix.Unlinkat(fd, "manifest.json", 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return errors.New("cannot invalidate published directory")
	}
	return nil
}

func (s *staging) failParentSync() error {
	syncErr := errors.New("cannot sync output parent")
	rollbackErr := s.rollbackPublished()
	if rollbackErr == nil {
		return syncErr
	}
	var unsettled *OutputUnsettledError
	if errors.As(rollbackErr, &unsettled) {
		unsettled.err = errors.Join(syncErr, unsettled.err)
		return unsettled
	}
	return errors.Join(syncErr, rollbackErr)
}

func (s *staging) checkPublishedAtTarget() error {
	var held, current unix.Stat_t
	if err := unix.Fstat(int(s.dir.Fd()), &held); err != nil {
		return errors.New("cannot inspect published directory")
	}
	if held.Uid != uint32(os.Getuid()) || uint32(held.Mode)&unix.S_IFMT != unix.S_IFDIR {
		return errors.New("unsafe published directory")
	}
	if err := unix.Fstatat(int(s.parent.Fd()), s.target, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil || held.Dev != current.Dev || held.Ino != current.Ino || current.Uid != held.Uid || uint32(current.Mode)&unix.S_IFMT != unix.S_IFDIR {
		return errors.New("published directory changed before rollback")
	}
	return nil
}

func (s *staging) rollbackPublished() error {
	invalidateErr := s.invalidate(int(s.dir.Fd()))
	if err := s.checkPublishedAtTarget(); err != nil {
		return &OutputUnsettledError{err: errors.Join(err, invalidateErr)}
	}
	if err := s.withdraw(int(s.parent.Fd()), s.target, s.name); err != nil {
		return s.discardPublished(errors.Join(errors.New("cannot withdraw published directory"), invalidateErr))
	}
	s.published = false
	if err := s.removeEntries(int(s.dir.Fd()), 0); err != nil {
		return err
	}
	if err := unix.Unlinkat(int(s.parent.Fd()), s.name, unix.AT_REMOVEDIR); err != nil {
		return errors.New("cannot remove withdrawn staging directory")
	}
	s.removed = true
	return nil
}

func (s *staging) discardPublished(steps error) error {
	failures := []error{steps}
	synced := true
	removed := false
	if err := s.removeEntries(int(s.dir.Fd()), 0); err != nil {
		failures = append(failures, err)
	} else {
		if err = s.syncDir(s.dir); err != nil {
			failures = append(failures, errors.New("cannot sync emptied output directory"))
			synced = false
		}
		if err = s.removePublishedDirectory(); err != nil {
			failures = append(failures, err)
		} else {
			removed = true
		}
	}
	if removed {
		s.published = false
		s.removed = true
		if err := s.syncParent(s.parent); err != nil {
			failures = append(failures, errors.New("cannot sync output parent after cleanup"))
			synced = false
		}
	}
	return &OutputUnsettledError{Cleaned: removed && synced, err: errors.Join(failures...)}
}

func (s *staging) removePublishedDirectory() error {
	if err := s.checkPublishedAtTarget(); err != nil {
		return err
	}
	if err := unix.Unlinkat(int(s.parent.Fd()), s.target, unix.AT_REMOVEDIR); err != nil {
		return errors.New("cannot remove emptied output directory")
	}
	return nil
}
