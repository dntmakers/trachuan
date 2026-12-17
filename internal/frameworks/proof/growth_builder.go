//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"gopkg.in/yaml.v3"
)

type GrowthBuildConfig struct {
	WorkDir       string
	Release       string
	RecipeVersion int
	Conn          *pgx.Conn
	Pool          *pgxpool.Pool
	CursorKey     []byte
	DocEmbedder   build.Embedder
	QueryEmbedder retrieval.Embedder
}

type BuiltGrowthPrefix struct {
	Fixture       string
	Order         string
	Prefix        string
	Release       string
	RecipeVersion int
	Engine        *serve.Engine
	ParserTable   parse.Table
	Retrieval     steprecipe.Retrieval
	Families      [][2]string
	pool          *pgxpool.Pool
	ownsPool      bool
}

func (b *BuiltGrowthPrefix) Close() {
	if b != nil && b.ownsPool && b.pool != nil {
		b.pool.Close()
		b.pool = nil
	}
}

func BuildGrowthPrefix(ctx context.Context, fixture GrowthFixture, prefixName string, cfg GrowthBuildConfig) (*BuiltGrowthPrefix, error) {
	if err := validateGrowthFixture(fixture); err != nil {
		return nil, fmt.Errorf("invalid growth fixture: %w", err)
	}
	prefix, ok := fixture.Prefix(prefixName)
	if !ok {
		return nil, fmt.Errorf("unknown growth prefix %q", prefixName)
	}
	if cfg.RecipeVersion != 2 && cfg.RecipeVersion != 4 {
		return nil, fmt.Errorf("unsupported growth recipe version %d", cfg.RecipeVersion)
	}
	if cfg.WorkDir == "" || cfg.Release == "" || len(cfg.CursorKey) < 32 {
		return nil, fmt.Errorf("invalid growth build configuration")
	}
	docEmbedder, queryEmbedder, err := selectGrowthEmbedders(fixture, cfg)
	if err != nil {
		return nil, err
	}
	if cfg.Conn == nil {
		return nil, fmt.Errorf("growth database connection required")
	}
	parserTable, sourceFiles, err := GrowthParserTable(prefix.Editions)
	if err != nil {
		return nil, err
	}
	sourceDir, workDir, err := stageGrowthWorkspace(cfg.WorkDir, cfg.Release, prefix.Editions, sourceFiles, fixture.CalibrationCases, parserTable)
	if err != nil {
		return nil, err
	}
	if err = runGrowthBuild(ctx, cfg, sourceDir, workDir, parserTable, docEmbedder, queryEmbedder); err != nil {
		return nil, err
	}
	pool := cfg.Pool
	ownsPool := false
	if pool == nil {
		pool, err = pgxpool.New(ctx, cfg.Conn.Config().ConnString())
		if err != nil {
			return nil, fmt.Errorf("open growth pool: %w", err)
		}
		ownsPool = true
	}
	engine, err := serve.Open(ctx, pool, queryEmbedder, serve.Options{
		ParserTable: parserTable,
		CursorKey:   append([]byte(nil), cfg.CursorKey...),
	})
	if err != nil {
		if ownsPool {
			pool.Close()
		}
		return nil, fmt.Errorf("open growth engine: %w", err)
	}
	var rawRecipe []byte
	if err = pool.QueryRow(ctx, `SELECT retrieval_recipe FROM release`).Scan(&rawRecipe); err != nil {
		if ownsPool {
			pool.Close()
		}
		return nil, fmt.Errorf("read growth retrieval recipe: %w", err)
	}
	decoded, err := steprecipe.DecodeRetrieval(rawRecipe)
	if err != nil {
		if ownsPool {
			pool.Close()
		}
		return nil, fmt.Errorf("decode growth retrieval recipe: %w", err)
	}
	if decoded.Version != cfg.RecipeVersion || decoded.Status != "measured" {
		if ownsPool {
			pool.Close()
		}
		return nil, fmt.Errorf("unexpected growth retrieval recipe state")
	}
	if cfg.RecipeVersion == 4 {
		wantFamilies, famErr := fixture.ExpectedFamilies(prefixName)
		if famErr != nil || !slices.Equal(decoded.Families, wantFamilies) {
			if ownsPool {
				pool.Close()
			}
			return nil, fmt.Errorf("growth families mismatch at open")
		}
	}
	return &BuiltGrowthPrefix{
		Fixture:       fixture.Name,
		Order:         prefix.Order,
		Prefix:        prefix.Name,
		Release:       cfg.Release,
		RecipeVersion: cfg.RecipeVersion,
		Engine:        engine,
		ParserTable:   parserTable,
		Retrieval:     decoded,
		Families:      decoded.Families,
		pool:          pool,
		ownsPool:      ownsPool,
	}, nil
}

func selectGrowthEmbedders(fixture GrowthFixture, cfg GrowthBuildConfig) (build.Embedder, retrieval.Embedder, error) {
	if fixture.Embedder == "synthetic" {
		if cfg.DocEmbedder != nil || cfg.QueryEmbedder != nil {
			return nil, nil, fmt.Errorf("synthetic growth fixture forbids external embedders")
		}
		return NewGrowthEmbedders(fixture)
	}
	if cfg.DocEmbedder == nil || cfg.QueryEmbedder == nil {
		return nil, nil, fmt.Errorf("service growth fixture requires pinned embedders")
	}
	return cfg.DocEmbedder, cfg.QueryEmbedder, nil
}

func stageGrowthWorkspace(root, release string, editions []GrowthEdition, sourceFiles map[string][]byte, calibration []GrowthCalibrationCase, table parse.Table) (string, string, error) {
	sourceDir := filepath.Join(root, "source")
	workDir := filepath.Join(root, "work")
	sourcesDir := filepath.Join(root, "sources")
	for _, dir := range []string{filepath.Join(sourceDir, "trachuan"), workDir, sourcesDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", "", fmt.Errorf("create growth workspace %s: %w", dir, err)
		}
	}
	reg := registry.Registry{Frameworks: make([]registry.Framework, 0, len(editions))}
	var titleBuf bytes.Buffer
	titleWriter := csv.NewWriter(&titleBuf)
	if err := titleWriter.Write([]string{"code", "version", "citation", "title"}); err != nil {
		return "", "", fmt.Errorf("write titles header: %w", err)
	}
	for _, ed := range editions {
		name := growthSourceFileName(ed)
		raw := sourceFiles[name]
		if err := os.WriteFile(filepath.Join(sourceDir, name), raw, 0600); err != nil {
			return "", "", fmt.Errorf("write growth source %s: %w", name, err)
		}
		released := ed.Released
		count := len(ed.Controls)
		sha := fmt.Sprintf("%x", sha256.Sum256(raw))
		file := registry.File{Path: name, SHA256: sha, Size: int64(len(raw)), Role: "catalog", Format: "oscal-json"}
		parseSource := ""
		if ed.CitationScheme == "cis-benchmark" {
			file.Role, file.Format, parseSource = "text", "pdf", name
		}
		fw := registry.Framework{
			Code:             ed.Code,
			Version:          ed.Version,
			Amends:           ed.Amends,
			Name:             ed.Name,
			Publisher:        ed.Publisher,
			Language:         ed.Language,
			Access:           ed.Access,
			Released:         &released,
			Ordinal:          ed.Ordinal,
			CitationScheme:   ed.CitationScheme,
			Aliases:          append([]string(nil), ed.Aliases...),
			Files:            []registry.File{file},
			Parser:           ed.ParserID,
			ParseSource:      parseSource,
			ExpectedControls: &count,
		}
		fw.LicenceKind = ed.LicenseKind
		fw.LicenceURL = ed.LicenseURL
		reg.Frameworks = append(reg.Frameworks, fw)
		for _, c := range ed.Controls {
			if err := titleWriter.Write([]string{ed.Code, ed.Version, c.Citation, c.Title}); err != nil {
				return "", "", fmt.Errorf("write title row: %w", err)
			}
		}
	}
	titleWriter.Flush()
	if err := titleWriter.Error(); err != nil {
		return "", "", fmt.Errorf("flush titles csv: %w", err)
	}
	regRaw, err := yaml.Marshal(reg)
	if err != nil {
		return "", "", fmt.Errorf("encode growth registry: %w", err)
	}
	if _, err := registry.ParseWithTable(bytes.NewReader(regRaw), table); err != nil {
		return "", "", fmt.Errorf("validate growth registry: %w", err)
	}
	if err := os.WriteFile(filepath.Join(sourcesDir, "frameworks.yaml"), regRaw, 0600); err != nil {
		return "", "", fmt.Errorf("write growth registry: %w", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "trachuan/titles.csv"), titleBuf.Bytes(), 0600); err != nil {
		return "", "", fmt.Errorf("write growth titles: %w", err)
	}
	if err := writeGrowthCalibrationFiles(filepath.Join(sourceDir, "trachuan"), release, calibration); err != nil {
		return "", "", err
	}
	return sourceDir, workDir, nil
}

func writeGrowthCalibrationFiles(trachuanDir, release string, calibration []GrowthCalibrationCase) error {
	var csvBuf bytes.Buffer
	w := csv.NewWriter(&csvBuf)
	if err := w.Write([]string{"id", "question", "framework_code", "version_label", "citation_norm", "expect_abstain", "notes", "adjudication", "reason", "expect_fail"}); err != nil {
		return fmt.Errorf("write calibration header: %w", err)
	}
	ids := make([]string, 0, len(calibration))
	for _, c := range calibration {
		ids = append(ids, c.ID)
		row := []string{c.ID, c.Question, c.Code, c.Version, c.Citation, "false", "", "accepted", "invented calibration", "false"}
		if c.Negative {
			row = []string{c.ID, c.Question, "absent", "", "", "true", "", "accepted", "invented calibration", "false"}
		}
		if err := w.Write(row); err != nil {
			return fmt.Errorf("write calibration row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return fmt.Errorf("flush calibration csv: %w", err)
	}
	csvBytes := csvBuf.Bytes()
	if err := os.WriteFile(filepath.Join(trachuanDir, "golden.csv"), csvBytes, 0600); err != nil {
		return fmt.Errorf("write calibration csv: %w", err)
	}
	review := fmt.Sprintf("reviews:\n  - release: '%s'\n    reviewer: coordinator\n    date: '2099-01-01'\n    csv_sha256: %x\n    added: [%s]\n    rejected: []\n    retargeted: []\n    note: invented calibration\n", release, sha256.Sum256(csvBytes), strings.Join(ids, ", "))
	if err := os.WriteFile(filepath.Join(trachuanDir, "golden-review.yaml"), []byte(review), 0600); err != nil {
		return fmt.Errorf("write calibration review: %w", err)
	}
	return nil
}

func runGrowthBuild(ctx context.Context, cfg GrowthBuildConfig, sourceDir, workDir string, table parse.Table, docEmbedder build.Embedder, queryEmbedder retrieval.Embedder) error {
	origWD, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read working directory: %w", err)
	}
	restoreEnv := func(name string) func() {
		prev, had := os.LookupEnv(name)
		return func() {
			if had {
				_ = os.Setenv(name, prev)
			} else {
				_ = os.Unsetenv(name)
			}
		}
	}
	defer restoreEnv("FRAMEWORKS_SOURCE_DIR")()
	defer restoreEnv("FRAMEWORKS_WORK_DIR")()
	defer restoreEnv("TMPDIR")()
	defer func() { _ = os.Chdir(origWD) }()

	if err := os.Chdir(cfg.WorkDir); err != nil {
		return fmt.Errorf("enter growth workspace: %w", err)
	}
	if err := os.Setenv("FRAMEWORKS_SOURCE_DIR", sourceDir); err != nil {
		return fmt.Errorf("set FRAMEWORKS_SOURCE_DIR: %w", err)
	}
	if err := os.Setenv("FRAMEWORKS_WORK_DIR", workDir); err != nil {
		return fmt.Errorf("set FRAMEWORKS_WORK_DIR: %w", err)
	}
	if err := os.Setenv("TMPDIR", cfg.WorkDir); err != nil {
		return fmt.Errorf("set TMPDIR: %w", err)
	}
	calKey := append([]byte(nil), cfg.CursorKey...)
	opener := func(ctx context.Context, conn *pgx.Conn) (build.CalibrationEngine, func(), error) {
		pool, poolErr := pgxpool.New(ctx, conn.Config().ConnString())
		if poolErr != nil {
			return nil, nil, poolErr
		}
		engine, openErr := serve.Open(ctx, pool, queryEmbedder, serve.Options{ParserTable: table, CursorKey: calKey})
		if openErr != nil {
			pool.Close()
			return nil, nil, openErr
		}
		return engine, pool.Close, nil
	}
	opts := build.RunOptions{
		TrialRetrieval4: cfg.RecipeVersion == 4,
		ParserTable:     table,
		PDFRuntime:      growthPDFRuntime{},
		OCRCapture:      ocr.CaptureService{},
	}
	if err := build.RunWithOptions(ctx, cfg.Release, io.Discard, docEmbedder, growthDatabase{conn: cfg.Conn}, opts, opener); err != nil {
		return fmt.Errorf("build growth prefix %s (recipe %d): %w", cfg.Release, cfg.RecipeVersion, err)
	}
	return nil
}
