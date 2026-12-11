package releaseverify

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func WalkDirectory(path string, visit func(stage string, fd int, err error) error) (int, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return -1, errors.New("path must be absolute and clean")
	}
	check := func(stage string, fd int, err error) error {
		if visit != nil {
			if visitErr := visit(stage, fd, err); visitErr != nil {
				return visitErr
			}
		}
		return err
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, check("root", -1, err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		if err = check("ancestor", fd, nil); err != nil {
			_ = unix.Close(fd)
			return -1, err
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if err = check("child", next, openErr); err != nil {
			if openErr == nil {
				_ = unix.Close(next)
			}
			return -1, err
		}
		fd = next
	}
	return fd, nil
}
