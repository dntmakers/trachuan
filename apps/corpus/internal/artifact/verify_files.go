package artifact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// VerifyFiles checks selected regular files against the manifest and returns its hash.
func VerifyFiles(dir string, names ...string) (string, error) {
	hash, _, _, err := verifyFilesCaptured(dir, "", "", 0, names...)
	return hash, err
}

func VerifyFilesCapturedBounded(dir, capture, manifestHash string, limit int64, names ...string) (string, map[string]string, []byte, error) {
	if manifestHash == "" || limit < 0 || limit == int64(^uint64(0)>>1) {
		return "", nil, nil, fmt.Errorf("invalid capture limit")
	}
	return verifyFilesCaptured(dir, capture, manifestHash, limit, names...)
}

func verifyFilesCaptured(dir, capture, manifestHash string, limit int64, names ...string) (string, map[string]string, []byte, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return "", nil, nil, fmt.Errorf("inspect artifact: %w", err)
	}
	if !info.IsDir() {
		return "", nil, nil, fmt.Errorf("artifact is not a directory: %s", dir)
	}
	info, err = os.Lstat(filepath.Join(dir, manifestName))
	if err != nil {
		return "", nil, nil, fmt.Errorf("inspect manifest: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, nil, fmt.Errorf("manifest is not a regular file")
	}
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return "", nil, nil, fmt.Errorf("read manifest: %w", err)
	}
	sum := sha256.Sum256(data)
	if manifestHash != "" && hex.EncodeToString(sum[:]) != manifestHash {
		return "", nil, nil, ErrManifestHashMismatch
	}
	entries, err := parseManifest(data)
	if err != nil {
		return "", nil, nil, err
	}
	var captured bytes.Buffer
	found := false
	for _, name := range names {
		if !filepath.IsLocal(name) || name == "." || name == manifestName || strings.ContainsAny(name, "\n\r") {
			return "", nil, nil, fmt.Errorf("invalid artifact path %q", name)
		}
		expected, ok := entries[filepath.ToSlash(name)]
		if !ok {
			return "", nil, nil, fmt.Errorf("manifest missing %q", name)
		}
		path := dir
		parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
		for i, part := range parts {
			path = filepath.Join(path, part)
			info, err = os.Lstat(path)
			if err != nil {
				return "", nil, nil, fmt.Errorf("inspect %s: %w", name, err)
			}
			if i < len(parts)-1 {
				if !info.IsDir() {
					return "", nil, nil, fmt.Errorf("artifact parent is not a directory: %s", name)
				}
			} else if !info.Mode().IsRegular() {
				return "", nil, nil, fmt.Errorf("artifact is not a regular file: %s", name)
			}
		}
		f, err := os.Open(path)
		if err != nil {
			return "", nil, nil, fmt.Errorf("open %s: %w", name, err)
		}
		h := sha256.New()
		destination := io.Writer(h)
		var reader io.Reader = f
		if name == capture {
			found = true
			destination = io.MultiWriter(h, &captured)
			reader = io.LimitReader(f, limit+1)
		}
		n, copyErr := io.Copy(destination, reader)
		closeErr := f.Close()
		if copyErr == nil && name == capture && n > limit {
			return "", nil, nil, fmt.Errorf("artifact member exceeds limit: %s", name)
		}
		if copyErr != nil {
			return "", nil, nil, fmt.Errorf("hash %s: %w", name, copyErr)
		}
		if closeErr != nil {
			return "", nil, nil, fmt.Errorf("close %s: %w", name, closeErr)
		}
		if hex.EncodeToString(h.Sum(nil)) != expected {
			return "", nil, nil, fmt.Errorf("manifest mismatch for %s", name)
		}
	}
	if capture != "" && !found {
		return "", nil, nil, fmt.Errorf("missing selected capture %s", capture)
	}
	return hex.EncodeToString(sum[:]), entries, captured.Bytes(), nil
}

func parseManifest(data []byte) (map[string]string, error) {
	entries := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		if len(line) < 67 || line[64:66] != "  " {
			return nil, fmt.Errorf("invalid manifest line")
		}
		digest, name := line[:64], line[66:]
		if _, err := hex.DecodeString(digest); err != nil {
			return nil, fmt.Errorf("invalid manifest hash: %w", err)
		}
		if _, ok := entries[name]; ok {
			return nil, fmt.Errorf("duplicate manifest entry %q", name)
		}
		entries[name] = digest
	}
	return entries, nil
}
