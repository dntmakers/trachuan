package build

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/builderurl"
)

type Config struct {
	SourceDir          string
	WorkDir            string
	RegistryPath       string
	FloorsPath         string
	TempDir            string
	BuilderDatabaseURL string
	BuilderDatabaseErr error
	BuilderTemplate    string
	PgDumpPath         string
	PgDumpErr          error
	PgRestorePath      string
	PgRestoreErr       error
	PDFInfoPath        string
	PDFInfoErr         error
	PDFToPPMPath       string
	PDFToPPMErr        error
	EmbedderURL        string
	QueryEmbedderURL   string
}

func (c Config) IsZero() bool {
	return c.SourceDir == "" &&
		c.WorkDir == "" &&
		c.RegistryPath == "" &&
		c.FloorsPath == "" &&
		c.TempDir == "" &&
		c.BuilderDatabaseURL == "" &&
		c.BuilderDatabaseErr == nil &&
		c.BuilderTemplate == "" &&
		c.PgDumpPath == "" &&
		c.PgDumpErr == nil &&
		c.PgRestorePath == "" &&
		c.PgRestoreErr == nil &&
		c.PDFInfoPath == "" &&
		c.PDFInfoErr == nil &&
		c.PDFToPPMPath == "" &&
		c.PDFToPPMErr == nil &&
		c.EmbedderURL == "" &&
		c.QueryEmbedderURL == ""
}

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
	var builderURL string
	var builderErr error
	if rawBuilder := os.Getenv("CORPUS_BUILDER_DATABASE_URL"); rawBuilder != "" {
		builderURL, builderErr = builderurl.Canonical(rawBuilder)
	}
	pgDumpPath, pgDumpErr := resolveExecutable(realCwd, os.Getenv("CORPUS_PG_DUMP"), "pg_dump", true)
	pgRestorePath, pgRestoreErr := resolveExecutable(realCwd, os.Getenv("CORPUS_PG_RESTORE"), "pg_restore", true)
	pdfInfoPath, pdfInfoErr := resolveExecutable(realCwd, "", "pdfinfo", false)
	pdfToPPMPath, pdfToPPMErr := resolveExecutable(realCwd, "", "pdftoppm", false)
	return Config{
		SourceDir:          resolvePathFromDir(realCwd, os.Getenv("FRAMEWORKS_SOURCE_DIR")),
		WorkDir:            resolvePathFromDir(realCwd, os.Getenv("FRAMEWORKS_WORK_DIR")),
		RegistryPath:       filepath.Join(realCwd, "sources", "frameworks.yaml"),
		FloorsPath:         filepath.Join(realCwd, "sources", "frameworks-floors.yaml"),
		BuilderDatabaseURL: builderURL,
		BuilderDatabaseErr: builderErr,
		BuilderTemplate:    os.Getenv("CORPUS_BUILDER_TEMPLATE"),
		PgDumpPath:         pgDumpPath,
		PgDumpErr:          pgDumpErr,
		PgRestorePath:      pgRestorePath,
		PgRestoreErr:       pgRestoreErr,
		PDFInfoPath:        pdfInfoPath,
		PDFInfoErr:         pdfInfoErr,
		PDFToPPMPath:       pdfToPPMPath,
		PDFToPPMErr:        pdfToPPMErr,
		EmbedderURL:        embedderURL,
		QueryEmbedderURL:   queryURL,
	}, nil
}

func resolveExecutable(cwd, value, fallback string, followLinks bool) (string, error) {
	if value == "" {
		value = fallback
	}
	if value == "" {
		return "", fmt.Errorf("executable name is required")
	}
	var candidate string
	if !strings.ContainsRune(value, filepath.Separator) {
		found, err := exec.LookPath(value)
		if err != nil {
			return "", fmt.Errorf("resolve executable %s: %w", value, err)
		}
		candidate = found
		if !filepath.IsAbs(candidate) {
			candidate = resolvePathFromDir(cwd, candidate)
		}
	} else {
		candidate = value
		if !filepath.IsAbs(candidate) {
			candidate = resolvePathFromDir(cwd, candidate)
		}
	}
	resolved := filepath.Clean(candidate)
	if followLinks {
		var err error
		resolved, err = filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", fmt.Errorf("resolve executable %s: %w", value, err)
		}
		resolved, err = filepath.Abs(resolved)
		if err != nil {
			return "", fmt.Errorf("resolve executable %s: %w", value, err)
		}
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() || info.Mode().Perm()&0111 == 0 {
		return "", fmt.Errorf("executable %s unavailable", value)
	}
	return resolved, nil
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
	if cfg.BuilderDatabaseURL != "" {
		if _, err = builderurl.Parse(cfg.BuilderDatabaseURL); err != nil {
			return Config{}, fmt.Errorf("builder database URL must be canonical: %w", err)
		}
	}
	for _, tool := range []struct{ name, path string }{
		{"pg_dump", cfg.PgDumpPath},
		{"pg_restore", cfg.PgRestorePath},
		{"pdfinfo", cfg.PDFInfoPath},
		{"pdftoppm", cfg.PDFToPPMPath},
	} {
		if tool.path != "" && !filepath.IsAbs(tool.path) {
			return Config{}, fmt.Errorf("%s path must be absolute", tool.name)
		}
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
