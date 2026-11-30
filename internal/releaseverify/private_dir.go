package releaseverify

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

var ErrUnsafePath = errors.New("unsafe private path")
var ErrPrivateIO = errors.New("private path I/O error")
var ErrPrivateAncestorMissing = errors.New("private path ancestor missing")

func privateIOError(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %v", ErrPrivateIO, err)
	}
	return fmt.Errorf("%w: %w", ErrPrivateIO, err)
}

func privateValidationError(err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return privateIOError(err)
	}
	return fmt.Errorf("invalid private path: %w", ErrUnsafePath)
}

func OpenPrivateDirectory(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, fmt.Errorf("invalid private directory: %w", ErrUnsafePath)
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, privateIOError(err)
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, part := range parts {
		sticky, checkErr := checkAncestor(fd)
		if checkErr == nil {
			checkErr = checkWorktree(fd)
		}
		if checkErr != nil {
			_ = unix.Close(fd)
			return nil, privateValidationError(checkErr)
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if openErr != nil {
			var st unix.Stat_t
			statErr := unix.Fstatat(fd, part, &st, unix.AT_SYMLINK_NOFOLLOW)
			_ = unix.Close(fd)
			if errors.Is(openErr, unix.ENOENT) && i == len(parts)-1 {
				return nil, fmt.Errorf("private directory absent: %w", fs.ErrNotExist)
			}
			if errors.Is(openErr, unix.ENOENT) {
				return nil, fmt.Errorf("%w: %w", ErrPrivateIO, ErrPrivateAncestorMissing)
			}
			if statErr == nil && st.Mode&unix.S_IFMT != unix.S_IFDIR {
				return nil, fmt.Errorf("invalid private directory: %w", ErrUnsafePath)
			}
			return nil, privateIOError(openErr)
		}
		_ = unix.Close(fd)
		var st unix.Stat_t
		if err = unix.Fstat(next, &st); err != nil {
			_ = unix.Close(next)
			return nil, privateIOError(err)
		}
		if checkStickyChild(sticky, st.Uid, uint32(os.Getuid())) != nil {
			_ = unix.Close(next)
			return nil, fmt.Errorf("unsafe private directory: %w", ErrUnsafePath)
		}
		fd = next
	}
	f := os.NewFile(uintptr(fd), "private directory")
	if err = checkWorktree(fd); err == nil {
		err = checkOwned(fd, unix.S_IFDIR, 0700, true)
	}
	if err != nil {
		_ = f.Close()
		return nil, privateValidationError(err)
	}
	return f, nil
}

func ValidateCreatedDirectoryAt(parent *os.File, name string, expected unix.Stat_t) error {
	if parent == nil || name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return errors.New("invalid created directory")
	}
	var st unix.Stat_t
	if err := unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if st.Dev != expected.Dev || st.Ino != expected.Ino || st.Uid != uint32(os.Getuid()) || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&07077 != 0 {
		return errors.New("invalid created directory")
	}
	if err := noACLAt(int(parent.Fd()), name); err != nil {
		return err
	}
	var after unix.Stat_t
	if err := unix.Fstatat(int(parent.Fd()), name, &after, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if after.Dev != st.Dev || after.Ino != st.Ino || after.Mode != st.Mode || after.Uid != st.Uid {
		return errors.New("created directory changed")
	}
	return nil
}

func ValidatePrivateDirectory(file *os.File) error {
	if file == nil {
		return errors.New("invalid private directory")
	}
	if err := checkWorktree(int(file.Fd())); err != nil {
		return privateValidationError(err)
	}
	if err := checkOwned(int(file.Fd()), unix.S_IFDIR, 0700, true); err != nil {
		return privateValidationError(err)
	}
	return nil
}

func ValidatePrivateFile(file *os.File) error {
	if file == nil {
		return errors.New("invalid private file")
	}
	if err := checkOwned(int(file.Fd()), unix.S_IFREG, 0600, true); err != nil {
		return privateValidationError(err)
	}
	return nil
}
