package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	SourceDir          string
	WorkDir            string
	RegistryPath       string
	FloorsPath         string
	TempDir            string
	BuilderDatabaseURL string
	BuilderTemplate    string
	PgRestorePath      string
}

func (c Config) isZero() bool { return c == (Config{}) }

func ConfigFromEnv() (Config, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, hide("resolve working directory", err)
	}
	realCwd, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return Config{}, hide("resolve working directory", err)
	}
	return Config{
		SourceDir:          resolvePathFromDir(realCwd, os.Getenv("FRAMEWORKS_SOURCE_DIR")),
		WorkDir:            resolvePathFromDir(realCwd, os.Getenv("FRAMEWORKS_WORK_DIR")),
		RegistryPath:       filepath.Join(realCwd, "sources", "frameworks.yaml"),
		FloorsPath:         filepath.Join(realCwd, "sources", "frameworks-floors.yaml"),
		BuilderDatabaseURL: os.Getenv("CORPUS_BUILDER_DATABASE_URL"),
		BuilderTemplate:    os.Getenv("CORPUS_BUILDER_TEMPLATE"),
		PgRestorePath:      os.Getenv("CORPUS_PG_RESTORE"),
	}, nil
}

func resolvePathFromDir(cwd, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	if strings.HasSuffix(cwd, string(filepath.Separator)) {
		return cwd + path
	}
	return cwd + string(filepath.Separator) + path
}

func resolveRunConfig(cfg Config) (Config, error) {
	if cfg.isZero() {
		return ConfigFromEnv()
	}
	return cfg, nil
}

func prepareConfig(cfg Config) (Config, error) {
	if cfg.SourceDir == "" {
		return Config{}, fmt.Errorf("FRAMEWORKS_SOURCE_DIR is required")
	}
	if !filepath.IsAbs(cfg.SourceDir) {
		return Config{}, fmt.Errorf("source directory must be absolute")
	}
	source, err := checkedDir(cfg.SourceDir)
	if err != nil {
		return Config{}, err
	}
	if cfg.WorkDir == "" {
		return Config{}, fmt.Errorf("FRAMEWORKS_WORK_DIR is required")
	}
	if !filepath.IsAbs(cfg.WorkDir) {
		return Config{}, fmt.Errorf("work directory must be absolute")
	}
	work, err := checkedDir(cfg.WorkDir)
	if err != nil {
		return Config{}, err
	}
	if cfg.RegistryPath == "" {
		return Config{}, fmt.Errorf("registry path is required")
	}
	if !filepath.IsAbs(cfg.RegistryPath) {
		return Config{}, fmt.Errorf("registry path must be absolute")
	}
	if cfg.FloorsPath != "" && !filepath.IsAbs(cfg.FloorsPath) {
		return Config{}, fmt.Errorf("floors path must be absolute")
	}
	if err = disableCoreDumps(); err != nil {
		return Config{}, err
	}
	tmpInput := cfg.TempDir
	if tmpInput == "" {
		tmpInput = filepath.Join(work, "tmp")
	} else if !filepath.IsAbs(tmpInput) {
		return Config{}, fmt.Errorf("temporary directory must be absolute")
	}
	tmp, err := checkedDir(tmpInput)
	if err != nil {
		return Config{}, err
	}
	if !contained(tmp, work) {
		return Config{}, unsafePathError{fmt.Errorf("temporary directory outside work directory")}
	}
	if err = makeDirectory(tmp); err != nil {
		return Config{}, err
	}
	cfg.SourceDir = source
	cfg.WorkDir = work
	cfg.TempDir = tmp
	return cfg, nil
}
