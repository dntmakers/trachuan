package sgcache

import (
	"fmt"
	"os"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func checkACL(fd int, directory bool) error {
	copyFD, err := unix.Dup(fd)
	if err != nil {
		return fmt.Errorf("duplicate descriptor: %w", err)
	}
	f := os.NewFile(uintptr(copyFD), "cache entry")
	defer func() { _ = f.Close() }()
	if directory {
		return releaseverify.ValidatePrivateDirectory(f)
	}
	return releaseverify.ValidatePrivateFile(f)
}

func install(dir int, temp, name string) error {
	return unix.RenameatxNp(dir, temp, dir, name, unix.RENAME_EXCL)
}
