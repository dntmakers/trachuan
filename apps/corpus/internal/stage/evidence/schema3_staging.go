package evidence

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func withSchema3PrivateFile(env stage.Env, prefix string, consume func(*os.File) error) (err error) {
	if consume == nil {
		return fmt.Errorf("staging consumer is missing")
	}
	parent := filepath.Join(env.Artifacts.Root, ".tmp")
	info, statErr := os.Lstat(parent)
	if statErr != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("artifact staging root is not private")
	}
	dir, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return fmt.Errorf("create evidence staging: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	file, err := os.CreateTemp(dir, "member-")
	if err != nil {
		return fmt.Errorf("create evidence staging file: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err = os.Remove(file.Name()); err != nil {
		return fmt.Errorf("unlink evidence staging file: %w", err)
	}
	return consume(file)
}
