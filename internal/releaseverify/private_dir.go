package releaseverify

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func OpenPrivateDirectory(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, errors.New("invalid private directory")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open private path")
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		sticky, checkErr := checkAncestor(fd)
		if checkErr == nil {
			checkErr = checkWorktree(fd)
		}
		if checkErr != nil {
			_ = unix.Close(fd)
			return nil, checkErr
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("cannot open private directory")
		}
		var st unix.Stat_t
		if err = unix.Fstat(next, &st); err != nil || checkStickyChild(sticky, st.Uid, uint32(os.Getuid())) != nil {
			_ = unix.Close(next)
			return nil, errors.New("unsafe private directory")
		}
		fd = next
	}
	f := os.NewFile(uintptr(fd), "private directory")
	if err = checkWorktree(fd); err == nil {
		err = checkOwned(fd, unix.S_IFDIR, 0700, true)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func ValidatePrivateFile(file *os.File) error {
	if file == nil {
		return errors.New("invalid private file")
	}
	return checkOwned(int(file.Fd()), unix.S_IFREG, 0600, true)
}
