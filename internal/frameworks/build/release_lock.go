package build

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func CheckReleaseEntry(work, rel string) error {
	if rel == "" || filepath.Base(rel) != rel || rel == "." || rel == ".." {
		return unsafePathError{fmt.Errorf("invalid release directory")}
	}
	info, err := os.Lstat(filepath.Join(work, rel))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return hide("inspect release directory", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return unsafePathError{fmt.Errorf("invalid release directory")}
	}
	return nil
}

func OpenRelease(work, rel string, create bool) (string, *os.File, error) {
	if err := CheckReleaseEntry(work, rel); err != nil {
		return "", nil, err
	}
	root, err := unix.Open(work, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", nil, hide("open work directory", err)
	}
	defer func() { _ = unix.Close(root) }()
	if create {
		if err = unix.Mkdirat(root, rel, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
			return "", nil, hide("create release directory", err)
		}
	}
	dir, err := unix.Openat(root, rel, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
			return "", nil, unsafePathError{fmt.Errorf("invalid release directory")}
		}
		return "", nil, hide("open release directory", err)
	}
	defer func() { _ = unix.Close(dir) }()
	var st unix.Stat_t
	if err = unix.Fstat(dir, &st); err != nil {
		return "", nil, hide("inspect release directory", err)
	}
	if st.Uid != uint32(os.Getuid()) || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&07777 != 0700 {
		return "", nil, unsafePathError{fmt.Errorf("invalid release directory")}
	}
	if err = unix.Fstatat(dir, ".lock", &st, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if st.Uid != uint32(os.Getuid()) || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 {
			return "", nil, unsafePathError{fmt.Errorf("invalid release lock")}
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return "", nil, hide("inspect release lock", err)
	}
	flags := unix.O_RDWR | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
	if create {
		flags |= unix.O_CREAT
	}
	fd, err := unix.Openat(dir, ".lock", flags, 0600)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EISDIR) {
			return "", nil, unsafePathError{fmt.Errorf("invalid release lock")}
		}
		return "", nil, hide("open release lock", err)
	}
	if err = unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return "", nil, hide("inspect release lock", err)
	}
	if st.Uid != uint32(os.Getuid()) || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Nlink != 1 {
		_ = unix.Close(fd)
		return "", nil, unsafePathError{fmt.Errorf("invalid release lock")}
	}
	return filepath.Join(work, rel), os.NewFile(uintptr(fd), "release lock"), nil
}
