package ocr

import (
	"errors"
	"path/filepath"
)

type proofBundleSource interface {
	path(kind, digest string) (string, error)
}

type liveBundleSource struct {
	root string
}

func (s liveBundleSource) path(kind, key string) (string, error) {
	if kind == "check-input" {
		kind = "vision"
	}
	return bundleLocation(s.root, kind, key)
}

type sealedBundleSource struct {
	root   string
	sealed *sealedFileReader
}

func (s sealedBundleSource) path(kind, digest string) (string, error) {
	if s.sealed == nil || s.sealed.root != s.root || (kind != "vision" && kind != "check" && kind != "check-input") || !validHex(digest, 64) {
		return "", errors.New("invalid sealed bundle location")
	}
	return filepath.Join(s.root, "ocr", kind, digest), nil
}
