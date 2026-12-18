package build

import (
	"fmt"
	"os"
	"os/exec"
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
	PgDumpPath         string
	PgRestorePath      string
	EmbedderURL        string
	QueryEmbedderURL   string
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
	embedderURL := os.Getenv("CORPUS_EMBEDDER_URL")
	if embedderURL == "" {
		embedderURL = "http://127.0.0.1:8092"
	}
	queryURL := os.Getenv("CORPUS_QUERY_EMBEDDER_URL")
	if queryURL == "" {
		queryURL = "http://127.0.0.1:8091"
	}
	return Config{
		SourceDir:          resolvePathFromDir(realCwd, os.Getenv("FRAMEWORKS_SOURCE_DIR")),
		WorkDir:            resolvePathFromDir(realCwd, os.Getenv("FRAMEWORKS_WORK_DIR")),
		RegistryPath:       filepath.Join(realCwd, "sources", "frameworks.yaml"),
		FloorsPath:         filepath.Join(realCwd, "sources", "frameworks-floors.yaml"),
		BuilderDatabaseURL: os.Getenv("CORPUS_BUILDER_DATABASE_URL"),
		BuilderTemplate:    os.Getenv("CORPUS_BUILDER_TEMPLATE"),
		PgDumpPath:         resolveExecutable(realCwd, os.Getenv("CORPUS_PG_DUMP"), "pg_dump"),
		PgRestorePath:      resolveExecutable(realCwd, os.Getenv("CORPUS_PG_RESTORE"), "pg_restore"),
		EmbedderURL:        embedderURL,
		QueryEmbedderURL:   queryURL,
	}, nil
}

func resolveExecutable(cwd, value, fallback string) string {
	if value == "" {
		value = fallback
	}
	if value == "" {
		return ""
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	if found, err := exec.LookPath(value); err == nil {
		if filepath.IsAbs(found) {
			return filepath.Clean(found)
		}
		if abs, absErr := filepath.Abs(found); absErr == nil {
			if realAbs, evalErr := filepath.EvalSymlinks(filepath.Dir(abs)); evalErr == nil {
				return filepath.Join(realAbs, filepath.Base(abs))
			}
			return abs
		}
		return filepath.Join(cwd, found)
	}
	if strings.ContainsRune(value, filepath.Separator) {
		return filepath.Join(cwd, value)
	}
	return value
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

func PrepareConfig(cfg Config) (Config, error) { return prepareConfig(cfg) }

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
	if strings.ContainsRune(cfg.PgDumpPath, filepath.Separator) && !filepath.IsAbs(cfg.PgDumpPath) {
		return Config{}, fmt.Errorf("pg_dump path must be absolute")
	}
	if strings.ContainsRune(cfg.PgRestorePath, filepath.Separator) && !filepath.IsAbs(cfg.PgRestorePath) {
		return Config{}, fmt.Errorf("pg_restore path must be absolute")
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
