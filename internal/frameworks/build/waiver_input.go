package build

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func ReadOCRWaiver(root *os.Root, name string) ([]byte, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxOCRWaiverBytes {
		return nil, errors.New("invalid OCR waiver file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxOCRWaiverBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read OCR waiver file: %w", err)
	}
	if len(data) > MaxOCRWaiverBytes {
		return nil, errors.New("OCR waiver file too large")
	}
	return data, nil
}
