package artifact

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type MemberError string

func (e MemberError) Error() string { return string(e) }

const (
	ErrManifestHashMismatch MemberError = "manifest hash mismatch"
	ErrUnlistedMember       MemberError = "unlisted artifact member"
)

func ReadVerifiedFile(dir, name, manifestHash string, maxBytes int64) ([]byte, error) {
	listed, _, data, err := ReadVerifiedMember(dir, name, manifestHash, maxBytes)
	if err != nil {
		return nil, err
	}
	if !listed {
		return nil, fmt.Errorf("manifest missing %q", name)
	}
	return data, nil
}

func ReadVerifiedMember(dir, name, manifestHash string, maxBytes int64) (bool, string, []byte, error) {
	if maxBytes < 0 || maxBytes == int64(^uint64(0)>>1) {
		return false, "", nil, fmt.Errorf("invalid artifact path or limit")
	}
	var data []byte
	listed, digest, err := StreamVerifiedMember(dir, name, manifestHash, func(r io.Reader) error {
		var readErr error
		data, readErr = io.ReadAll(io.LimitReader(r, maxBytes+1))
		if readErr == nil && int64(len(data)) > maxBytes {
			return fmt.Errorf("artifact file exceeds limit: %s", name)
		}
		return readErr
	})
	return listed, digest, data, err
}

func StreamVerifiedMember(dir, name, manifestHash string, consume func(io.Reader) error) (bool, string, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false, "", fmt.Errorf("invalid artifact directory")
	}
	manifestPath := filepath.Join(dir, manifestName)
	info, err = os.Lstat(manifestPath)
	if err != nil || !info.Mode().IsRegular() {
		return false, "", fmt.Errorf("invalid artifact manifest")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return false, "", fmt.Errorf("read manifest: %w", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != manifestHash {
		return false, "", ErrManifestHashMismatch
	}
	entries, err := parseManifest(data)
	if err != nil {
		return false, "", err
	}
	if !filepath.IsLocal(name) || name == "." || name == manifestName || strings.ContainsAny(name, "\n\r") {
		return false, "", fmt.Errorf("invalid artifact path or limit")
	}
	expected, ok := entries[filepath.ToSlash(name)]
	if !ok {
		_, inspectErr := os.Lstat(filepath.Join(dir, name))
		if inspectErr == nil {
			return false, "", fmt.Errorf("%w: %s", ErrUnlistedMember, name)
		}
		if !os.IsNotExist(inspectErr) {
			return false, "", fmt.Errorf("inspect %s: %w", name, inspectErr)
		}
		return false, "", nil
	}
	path := dir
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err = os.Lstat(path)
		if err != nil {
			return false, "", fmt.Errorf("inspect %s: %w", name, err)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return false, "", fmt.Errorf("artifact parent is not a directory: %s", name)
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return false, "", fmt.Errorf("artifact is not a regular file: %s", name)
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return false, "", fmt.Errorf("open %s: %w", name, err)
	}
	h := sha256.New()
	reader := io.TeeReader(f, h)
	consumeErr := consume(reader)
	var copyErr error
	if consumeErr == nil {
		_, copyErr = io.Copy(io.Discard, reader)
	}
	closeErr := f.Close()
	if joinedErr := errors.Join(consumeErr, copyErr, closeErr); joinedErr != nil {
		return false, "", joinedErr
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != expected {
		return false, "", fmt.Errorf("manifest mismatch for %s", name)
	}
	return true, expected, nil
}
