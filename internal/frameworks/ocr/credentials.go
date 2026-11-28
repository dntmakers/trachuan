package ocr

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func readCredentials(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("missing credentials")
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open credentials")
	}
	f := os.NewFile(uintptr(fd), "credentials")
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 1_048_576 {
		return nil, errors.New("invalid credentials file")
	}
	data, err := io.ReadAll(io.LimitReader(f, 1_048_577))
	if err != nil || len(data) == 0 || len(data) > 1_048_576 {
		return nil, errors.New("invalid credentials file")
	}
	return data, nil
}
