package releasefetch

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func directoryNames(fd int) ([]string, error) {
	copyFD, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot inspect staging directory")
	}
	f := os.NewFile(uintptr(copyFD), "staging entries")
	names, readErr := f.Readdirnames(-1)
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return nil, errors.New("cannot inspect staging directory")
	}
	return names, nil
}
func (s *staging) checkEntries() error {
	if s.image {
		return checkStagedEntries(int(s.dir.Fd()), "manifest.json", "manifest.sigstore.json", "host-bundle.tar.gz")
	}
	return checkStagedEntriesForKind(int(s.dir.Fd()), s.pairOnly)
}
func checkStagedEntriesForKind(fd int, pairOnly bool) error {
	if pairOnly {
		return checkStagedEntries(fd, "manifest.json", "manifest.sigstore.json")
	}
	return checkStagedEntries(fd, "manifest.json", "manifest.sigstore.json", "corpus.dump")
}
func checkStagedEntries(fd int, entries ...string) error {
	names, err := directoryNames(fd)
	if err != nil {
		return err
	}
	expected := map[string]bool{}
	for _, name := range entries {
		expected[name] = true
	}
	if len(names) != len(expected) {
		return errors.New("unexpected staging entries")
	}
	for _, name := range names {
		if !expected[name] {
			return errors.New("unexpected staging entry")
		}
		var st unix.Stat_t
		if err = unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Getuid()) || uint32(st.Mode)&07777 != 0600 {
			return errors.New("unsafe staged file")
		}
	}
	return nil
}
func removeStagedEntries(fd, depth int) error {
	if depth > 128 {
		return errors.New("staging nesting limit")
	}
	names, err := directoryNames(fd)
	if err != nil {
		return err
	}
	for _, name := range names {
		var st unix.Stat_t
		if err = unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return errors.New("cannot inspect staged entry")
		}
		flags := 0
		if uint32(st.Mode)&unix.S_IFMT == unix.S_IFDIR {
			child, openErr := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if openErr != nil {
				return errors.New("cannot open staged directory")
			}
			removeErr := removeStagedEntries(child, depth+1)
			closeErr := unix.Close(child)
			if removeErr != nil || closeErr != nil {
				return errors.New("cannot remove staged directory")
			}
			flags = unix.AT_REMOVEDIR
		}
		if err = unix.Unlinkat(fd, name, flags); err != nil {
			return errors.New("cannot remove staged entry")
		}
	}
	return nil
}
