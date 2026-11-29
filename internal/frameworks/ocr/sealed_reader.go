package ocr

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
)

type sealedFileReader struct {
	root  string
	bound map[string]string
}

func (s sealedFileReader) read(path string, limit int64) ([]byte, error) {
	digest, ok := s.bound[path]
	if !ok || !filepath.IsLocal(path) || filepath.ToSlash(filepath.Clean(path)) != path || !strings.HasPrefix(path, "ocr/") || limit < 0 {
		return nil, errors.New("OCR snapshot integrity: unbound path")
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(s.root, filepath.Dir(path)))
	if err != nil {
		return nil, fmt.Errorf("OCR snapshot integrity: %w", err)
	}
	defer func() { _ = dir.Close() }()
	file, err := openPrivateAt(dir, filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("OCR snapshot integrity: %w", err)
	}
	defer func() { _ = file.Close() }()
	h := sha256.New()
	data, err := io.ReadAll(io.TeeReader(io.LimitReader(file, limit+1), h))
	if err != nil {
		return nil, fmt.Errorf("OCR snapshot integrity: %w", err)
	}
	if int64(len(data)) > limit || hex.EncodeToString(h.Sum(nil)) != digest {
		return nil, errors.New("OCR snapshot integrity: size or digest mismatch")
	}
	return data, nil
}
