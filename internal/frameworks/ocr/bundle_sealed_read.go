package ocr

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
)

func (s sealedFileReader) readPath(path string, limit int64) ([]byte, error) {
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		return nil, err
	}
	return s.read(filepath.ToSlash(rel), limit)
}

func readBundleManifest(dir *os.File, path string, sealed *sealedFileReader) ([]byte, error) {
	if sealed == nil {
		return readPrivateAt(dir, "manifest.json", 1024*1024)
	}
	return sealed.readPath(filepath.Join(path, "manifest.json"), 1024*1024)
}

func verifySourceMember(sealed *sealedFileReader, dir *os.File, path, name string, ref fileReference, limit int64, consume func(io.Reader) error) error {
	if sealed == nil {
		return verifyBundleMember(dir, name, ref, limit, consume)
	}
	if ref.Size < 1 || ref.Size > limit {
		return errors.New("invalid bundle member size")
	}
	data, err := sealed.readPath(filepath.Join(path, name), ref.Size)
	if err != nil {
		return err
	}
	if int64(len(data)) != ref.Size || hashLine(data) != ref.SHA256 {
		return errors.New("bundle member digest mismatch")
	}
	if consume != nil {
		return consume(bytes.NewReader(data))
	}
	return nil
}
