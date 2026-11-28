package releaseverify

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func ReadPrivateFile(path string, limit int64) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || limit <= 0 {
		return nil, errors.New("invalid private file path")
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open private path")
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
		flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
		if i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		}
		next, openErr := unix.Openat(fd, part, flags, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("cannot open private file")
		}
		var st unix.Stat_t
		if err = unix.Fstat(next, &st); err != nil || checkStickyChild(sticky, st.Uid, uint32(os.Getuid())) != nil {
			_ = unix.Close(next)
			return nil, errors.New("unsafe private file path")
		}
		fd = next
	}
	f := os.NewFile(uintptr(fd), "private file")
	defer func() { _ = f.Close() }()
	if checkErr := checkOwned(fd, unix.S_IFREG, 0600, true); checkErr != nil {
		return nil, checkErr
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit || len(data) == 0 {
		return nil, errors.New("invalid private file")
	}
	return data, nil
}
