package export

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

var bundleFilenames = [5]string{
	IdentityFilename,
	ChangesFilename,
	ExportManifestFilename,
	ReleaseManifestFilename,
	ReleaseSigstoreFilename,
}

type staging struct {
	parent        *os.File
	dir           *os.File
	name          string
	target        string
	published     bool
	removed       bool
	syncParent    func(*os.File) error
	withdraw      func(int, string, string) error
	removeEntries func(int) error
}

func newStaging(parent *os.File, targetName string) (*staging, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, errors.New("cannot create staging directory")
	}
	stageName := ".frameworks-export-" + hex.EncodeToString(random[:])
	if err := unix.Mkdirat(int(parent.Fd()), stageName, 0700); err != nil {
		return nil, errors.New("cannot create staging directory")
	}
	fd, err := unix.Openat(int(parent.Fd()), stageName, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = unix.Unlinkat(int(parent.Fd()), stageName, unix.AT_REMOVEDIR)
		return nil, errors.New("cannot open staging directory")
	}
	if chmodErr := unix.Fchmod(fd, 0700); chmodErr != nil {
		_ = unix.Close(fd)
		_ = unix.Unlinkat(int(parent.Fd()), stageName, unix.AT_REMOVEDIR)
		return nil, errors.New("cannot secure staging directory")
	}
	return &staging{
		parent:        parent,
		dir:           os.NewFile(uintptr(fd), "staging"),
		name:          stageName,
		target:        targetName,
		syncParent:    (*os.File).Sync,
		withdraw:      renameExclusive,
		removeEntries: removeStagedEntries,
	}, nil
}

func allowedBundleFile(name string) bool {
	for _, allowed := range bundleFilenames {
		if name == allowed {
			return true
		}
	}
	return false
}

func (s *staging) writeFile(name string, data []byte) error {
	if !allowedBundleFile(name) {
		return errors.New("invalid staged bundle filename")
	}
	fd, err := unix.Openat(int(s.dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return errors.New("cannot create staged file")
	}
	f := os.NewFile(uintptr(fd), name)
	if chmodErr := unix.Fchmod(fd, 0600); chmodErr != nil {
		_ = f.Close()
		return errors.New("cannot secure staged file")
	}
	if _, writeErr := f.Write(data); writeErr != nil {
		_ = f.Close()
		return errors.New("cannot write staged file")
	}
	if syncErr := f.Sync(); syncErr != nil {
		_ = f.Close()
		return errors.New("cannot sync staged file")
	}
	if closeErr := f.Close(); closeErr != nil {
		return errors.New("cannot close staged file")
	}
	return nil
}

func (s *staging) checkEntries(expectedSizes map[string]int64) error {
	names, err := directoryNames(int(s.dir.Fd()))
	if err != nil {
		return errors.New("cannot inspect staging directory")
	}
	if len(names) != len(expectedSizes) {
		return errors.New("unexpected staging entries")
	}
	seen := make(map[string]bool, len(expectedSizes))
	for _, name := range names {
		wantSize, ok := expectedSizes[name]
		if !ok || seen[name] {
			return errors.New("unexpected staging entry")
		}
		seen[name] = true
		var st unix.Stat_t
		if statErr := unix.Fstatat(int(s.dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); statErr != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Getuid()) || uint32(st.Mode)&07777 != 0600 || st.Size != wantSize {
			return errors.New("unsafe staged file")
		}
	}
	return nil
}

func (s *staging) publish(ctx context.Context, expectedSizes map[string]int64) error {
	if err := s.checkEntries(expectedSizes); err != nil {
		return err
	}
	if err := s.dir.Sync(); err != nil {
		return errors.New("cannot sync staging directory")
	}
	if err := ctx.Err(); err != nil {
		return errors.New("export cancelled")
	}
	if err := renameExclusive(int(s.parent.Fd()), s.name, s.target); err != nil {
		return errors.New("cannot publish output directory")
	}
	s.published = true
	if err := s.syncParent(s.parent); err != nil {
		if rollbackErr := s.rollbackPublished(); rollbackErr != nil {
			if s.published {
				return errors.Join(errors.New("output published but parent sync failed"), rollbackErr)
			}
			return errors.Join(errors.New("cannot sync output parent"), rollbackErr)
		}
		return errors.New("cannot sync output parent")
	}
	return nil
}

func (s *staging) rollbackPublished() error {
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
	if err := s.withdraw(int(s.parent.Fd()), s.target, s.name); err != nil {
		return errors.New("cannot withdraw published directory")
	}
	s.published = false
	if err := s.removeEntries(int(s.dir.Fd())); err != nil {
		return err
	}
	if err := unix.Unlinkat(int(s.parent.Fd()), s.name, unix.AT_REMOVEDIR); err != nil {
		return errors.New("cannot remove withdrawn staging directory")
	}
	s.removed = true
	return nil
}

func (s *staging) close() error {
	var result error
	if !s.published && !s.removed {
		if err := s.removeEntries(int(s.dir.Fd())); err != nil {
			result = err
		}
	}
	if err := s.dir.Close(); err != nil && result == nil {
		result = errors.New("cannot close staging directory")
	}
	if !s.published && !s.removed {
		if err := unix.Unlinkat(int(s.parent.Fd()), s.name, unix.AT_REMOVEDIR); err != nil && result == nil {
			result = errors.New("cannot remove staging directory")
		}
	}
	return result
}

func removeStagedEntries(fd int) error {
	for _, name := range bundleFilenames {
		if err := unix.Unlinkat(fd, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
			return errors.New("cannot remove staged file")
		}
	}
	return nil
}
