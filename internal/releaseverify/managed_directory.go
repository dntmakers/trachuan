package releaseverify

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func OpenManagedDirectory(home string, suffix []string, create bool) (*os.File, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home || home == "/" || len(suffix) == 0 {
		return nil, errors.New("invalid managed directory")
	}
	parts := strings.Split(strings.TrimPrefix(home, "/"), "/")
	homeDepth := len(parts)
	for _, part := range suffix {
		if part == "" || part == "." || part == ".." || strings.Contains(part, "/") {
			return nil, errors.New("invalid managed directory")
		}
	}
	parts = append(parts, suffix...)
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open managed path")
	}
	for i, part := range parts {
		sticky, checkErr := checkAncestor(fd)
		if checkErr == nil {
			checkErr = checkWorktree(fd)
		}
		if checkErr != nil {
			_ = unix.Close(fd)
			return nil, checkErr
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(openErr, unix.ENOENT) && create && i >= homeDepth {
			if makeErr := unix.Mkdirat(fd, part, 0700); makeErr != nil && !errors.Is(makeErr, unix.EEXIST) {
				_ = unix.Close(fd)
				return nil, errors.New("cannot create managed directory")
			}
			if syncErr := unix.Fsync(fd); syncErr != nil {
				_ = unix.Close(fd)
				return nil, errors.New("cannot sync managed directory")
			}
			next, openErr = unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		}
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("cannot open managed directory")
		}
		var st unix.Stat_t
		if err = unix.Fstat(next, &st); err != nil || checkStickyChild(sticky, st.Uid, uint32(os.Getuid())) != nil {
			_ = unix.Close(next)
			return nil, errors.New("unsafe managed directory")
		}
		fd = next
	}
	result := os.NewFile(uintptr(fd), "managed directory")
	if err = checkWorktree(fd); err == nil {
		err = checkOwned(fd, unix.S_IFDIR, 0700, true)
	}
	if err != nil {
		_ = result.Close()
		return nil, err
	}
	return result, nil
}
