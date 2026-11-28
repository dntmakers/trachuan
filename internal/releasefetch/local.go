package releasefetch

import (
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func openLocal(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, errors.New("invalid local dump path")
	}
	dir, err := openDirectory(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	sticky, err := releaseverify.CheckDirectoryAncestor(int(dir.Fd()))
	if err != nil {
		return nil, errors.New("unsafe local dump parent")
	}
	fd, err := unix.Openat(int(dir.Fd()), filepath.Base(path), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open local dump")
	}
	f := os.NewFile(uintptr(fd), "local dump")
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, errors.New("invalid local dump")
	}
	if sticky {
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || st.Uid != uint32(os.Getuid()) {
			_ = f.Close()
			return nil, errors.New("unsafe sticky directory child")
		}
	}
	return f, nil
}
