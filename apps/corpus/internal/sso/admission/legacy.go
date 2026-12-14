package admission

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var ErrLegacyState = errors.New("legacy state")

func CheckLegacy(dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return fmt.Errorf("%w: invalid state directory", ErrLegacyState)
	}
	parent := filepath.Dir(dir)
	for path := parent; ; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				info, err = os.Stat(path)
			}
			if err != nil || !info.IsDir() {
				return fmt.Errorf("%w: ambiguous parent", ErrLegacyState)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) || path == filepath.Dir(path) {
			return fmt.Errorf("%w: ambiguous parent", ErrLegacyState)
		}
	}
	legacy := filepath.Join(parent, "locks")
	info, err := os.Lstat(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: ambiguous directory", ErrLegacyState)
	}
	for _, name := range []string{"sso.lock", "sso-state.json", "sso-open"} {
		_, err := os.Lstat(filepath.Join(legacy, name))
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: old entry or ambiguous lookup", ErrLegacyState)
		}
	}
	return nil
}
