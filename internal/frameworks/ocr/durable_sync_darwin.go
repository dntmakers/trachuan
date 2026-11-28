//go:build darwin

package ocr

import (
	"golang.org/x/sys/unix"
	"os"
)

func syncFilePlatform(file *os.File) error {
	_, err := unix.FcntlInt(file.Fd(), unix.F_FULLFSYNC, 0)
	return err
}
