package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func ReadOCRWaiver(root *os.Root, name string) ([]byte, error) {
	return readPrivateOCRFile(root, name, MaxOCRWaiverBytes, "waiver")
}

func ReadOCRApprovals(root *os.Root, name string) ([]byte, error) {
	return readPrivateOCRFile(root, name, MaxOCRApprovalBytes, "approval")
}

func readPrivateOCRFile(root *os.Root, name string, limit int64, kind string) ([]byte, error) {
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
		return nil, fmt.Errorf("invalid OCR %s file", kind)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read OCR %s file: %w", kind, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("OCR %s file too large", kind)
	}
	return data, nil
}

func privateInputLimit(name string) int64 {
	switch name {
	case "trachuan/ocr-waivers.yaml":
		return MaxOCRWaiverBytes
	case ocrApprovalsInput:
		return MaxOCRApprovalBytes
	}
	return -1
}

func readSnapshotFile(dir, name string) ([]byte, error) {
	return readFileBounded(filepath.Join(dir, filepath.FromSlash(name)), privateInputLimit(name))
}
