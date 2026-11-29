package ocr

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func cleanEstimateTemps(dir *os.File) error {
	fd, err := unix.Openat(int(dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open estimate directory: %w", err)
	}
	reader := os.NewFile(uintptr(fd), "estimate directory")
	defer func() { _ = reader.Close() }()
	sequence := &ledgerSequence{}
	for {
		names, readErr := reader.Readdirnames(256)
		for _, name := range names {
			if err := sequence.removePageTemporary(reader, name); err != nil {
				return fmt.Errorf("remove estimate temporary: %w", err)
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("read estimate directory: %w", readErr)
		}
	}
}
