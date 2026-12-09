package batchapi

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

func ReadCaptureDirectory(root, dir string) ([]os.DirEntry, error) {
	f, err := openCaptureDirectory(root, dir, nil)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, fmt.Errorf("list capture directory: %w", err)
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}
