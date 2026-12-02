package build

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func ReadOCRWaiver(root *os.Root, name string) ([]byte, error) {
	return readPrivateOCRFile(root, name, MaxOCRWaiverBytes)
}

func ReadOCRApprovals(root *os.Root, name string) ([]byte, error) {
	return readPrivateOCRFile(root, name, MaxOCRApprovalBytes)
}

func readPrivateOCRFile(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("invalid private OCR file")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read private OCR file: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, errors.New("private OCR file too large")
	}
	return data, nil
}
