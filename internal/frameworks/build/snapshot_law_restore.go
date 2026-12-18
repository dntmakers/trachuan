package build

import (
	"fmt"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/lawinput"
)

func lawRestoreToolError(cfg Config) error {
	if cfg.BuilderDatabaseErr != nil {
		return cfg.BuilderDatabaseErr
	}
	return cfg.PgRestoreErr
}

func lawRestoreConfig(cfg Config) (lawinput.RestoreConfig, error) {
	if cfg.WorkDir == "" {
		return lawinput.RestoreConfig{}, fmt.Errorf("work directory is required")
	}
	checkedWork, err := checkedDir(cfg.WorkDir)
	if err != nil {
		return lawinput.RestoreConfig{}, err
	}
	tmpInput := cfg.TempDir
	if tmpInput == "" {
		tmpInput = filepath.Join(checkedWork, "tmp")
	}
	tmp, err := checkedDir(tmpInput)
	if err != nil {
		return lawinput.RestoreConfig{}, err
	}
	if !contained(tmp, checkedWork) {
		return lawinput.RestoreConfig{}, unsafePathError{fmt.Errorf("temporary directory outside work directory")}
	}
	if err = makeDirectory(tmp); err != nil {
		return lawinput.RestoreConfig{}, err
	}
	restoreCfg := lawinput.NewRestoreConfig(cfg.BuilderDatabaseURL, cfg.BuilderTemplate, cfg.PgRestorePath, tmp)
	restoreCfg.ConfigErr = lawRestoreToolError(cfg)
	return restoreCfg, nil
}
