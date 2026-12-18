package ocr

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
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
		return readPrivateAt(dir, "manifest.json", maxBundleManifestBytes)
	}
	return sealed.readPath(filepath.Join(path, "manifest.json"), maxBundleManifestBytes)
}

func verifySourceMember(sealed *sealedFileReader, dir *os.File, path, name string, ref fileReference, limit int64, consume func(io.Reader) error) error {
	if sealed == nil {
		return verifyBundleMember(dir, name, ref, limit, consume)
	}
	rel, err := filepath.Rel(sealed.root, filepath.Join(path, name))
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)
	bound, ok := sealed.bound[rel]
	if !ok || !filepath.IsLocal(rel) || filepath.ToSlash(filepath.Clean(rel)) != rel || !strings.HasPrefix(rel, "ocr/") || bound != ref.SHA256 {
		return errors.New("OCR snapshot integrity: unbound or mismatched member")
	}
	return verifyBundleMember(dir, name, ref, limit, consume)
}
