package build

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func ReadOCRWaiver(root *os.Root, name string) ([]byte, error) {
	return readPrivateInputFile(root, name, MaxOCRWaiverBytes, "OCR waiver")
}

func ReadOCRApprovals(root *os.Root, name string) ([]byte, error) {
	return readPrivateInputFile(root, name, MaxOCRApprovalBytes, "OCR approval")
}

func readMappingEdges(root *os.Root, name string) ([]byte, error) {
	return readPrivateInputFile(root, name, MaxMappingEdgesBytes, "mapping edges")
}

func readPrivateInputFile(root *os.Root, name string, limit int64, label string) ([]byte, error) {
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
		return nil, fmt.Errorf("invalid %s file", label)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s file: %w", label, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s file too large", label)
	}
	return data, nil
}

func privateInputLimit(name string) int64 {
	switch name {
	case "trachuan/ocr-waivers.yaml":
		return MaxOCRWaiverBytes
	case ocrApprovalsInput:
		return MaxOCRApprovalBytes
	case mappingEdgesInput:
		return MaxMappingEdgesBytes
	case previousReportInput, previousGoldenInput:
		return MaxPreviousReportBytes
	case previousIdentityInput:
		return MaxPreviousIdentityBytes
	case previousManifestInput:
		return MaxPreviousManifestBytes
	case previousSigstoreInput:
		return MaxPreviousSigstoreBytes
	}
	return lawInputLimit(name)
}

func readSnapshotFile(dir, name string) ([]byte, error) {
	return readFileBounded(filepath.Join(dir, filepath.FromSlash(name)), privateInputLimit(name))
}
