package migrations

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
)

func LatestVersion() (int64, error) {
	return latestVersion(FS)
}

func latestVersion(fsys fs.FS) (int64, error) {
	paths, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return 0, fmt.Errorf("read auth migration sources: %w", err)
	}
	var latest int64
	for _, path := range paths {
		version, parseErr := goose.NumericComponent(path)
		if parseErr != nil {
			return 0, fmt.Errorf("read auth migration version: %w", parseErr)
		}
		latest = max(latest, version)
	}
	if latest <= 0 {
		return 0, errors.New("no auth migrations embedded")
	}
	return latest, nil
}
