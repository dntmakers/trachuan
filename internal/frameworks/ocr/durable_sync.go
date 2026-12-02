package ocr

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"

	"danny.vn/trachuan/internal/releaseverify"
)

var syncFile = syncFilePlatform
var syncDirectory = syncDirectoryPlatform
var renamePublished = func(dir int, from, to string, replace bool) error {
	if replace {
		return unix.Renameat(dir, from, dir, to)
	}
	return renameExclusive(dir, from, to)
}

func syncPrivateAt(dir *os.File, name string) error {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), name)
	defer func() { _ = file.Close() }()
	var stat unix.Stat_t
	if err := releaseverify.ValidatePrivateFile(file); err != nil {
		return err
	}
	if err := unix.Fstat(fd, &stat); err != nil || stat.Nlink != 1 {
		return errors.New("invalid OCR state link")
	}
	return syncFile(file)
}

func syncDirectoryPlatform(file *os.File) error { return file.Sync() }
