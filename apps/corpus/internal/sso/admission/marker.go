package admission

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func acquireMarker(dir string) (os.FileInfo, bool, error) {
	path := filepath.Join(dir, "sso-open")
	f, err := openPrivate(path, syscall.O_CREAT|syscall.O_EXCL|syscall.O_RDWR)
	exists := false
	if errors.Is(err, syscall.EEXIST) {
		exists = true
		f, err = openPrivate(path, syscall.O_RDONLY)
	}
	if err != nil {
		return nil, false, err
	}
	info, statErr := f.Stat()
	if statErr == nil && info.Size() != 0 {
		statErr = errors.New("invalid open marker")
	}
	if statErr == nil && !exists {
		statErr = f.Sync()
	}
	closeErr := f.Close()
	if statErr != nil {
		return nil, false, fmt.Errorf("open marker: %w", statErr)
	}
	if closeErr != nil {
		return nil, false, fmt.Errorf("close marker: %w", closeErr)
	}
	if !exists {
		if err := syncDir(dir); err != nil {
			return nil, false, err
		}
	}
	return info, exists, nil
}
