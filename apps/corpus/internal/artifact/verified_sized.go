package artifact

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func ReadSizedVerifiedMember(dir, name, digest string, size int64) ([]byte, error) {
	if !filepath.IsLocal(name) || name == "." || name == manifestName || strings.ContainsAny(name, "\n\r") || size < 0 || size == int64(^uint64(0)>>1) {
		return nil, fmt.Errorf("invalid artifact member or size")
	}
	path := dir
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if err != nil || (i < len(parts)-1 && !info.IsDir()) || (i == len(parts)-1 && !info.Mode().IsRegular()) {
			return nil, fmt.Errorf("invalid artifact member")
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, readErr := readSizedVerified(file, digest, size)
	closeErr := file.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return data, nil
}

func readSizedVerified(reader io.Reader, digest string, size int64) ([]byte, error) {
	if size < 0 || size == int64(^uint64(0)>>1) {
		return nil, fmt.Errorf("invalid artifact member size")
	}
	data, err := io.ReadAll(io.LimitReader(reader, size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size {
		return nil, fmt.Errorf("artifact member size changed")
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, fmt.Errorf("artifact member digest changed")
	}
	return data, nil
}
