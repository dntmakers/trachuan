//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
)

type GrowthBuildConfig struct {
	WorkDir       string
	Release       string
	RecipeVersion int
	Conn          *pgx.Conn
	CursorKey     []byte
	DocEmbedder   build.Embedder
	QueryEmbedder retrieval.Embedder
	Tools         build.Config
	OpenPool      func(context.Context) (*pgxpool.Pool, error)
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
	workspace     string
}

func (b *BuiltGrowthPrefix) Close() {
	if b != nil && b.workspace != "" {
		_ = os.RemoveAll(b.workspace)
		b.workspace = ""
	}
}

func BuildGrowthPrefix(ctx context.Context, fixture GrowthFixture, prefixName string, cfg GrowthBuildConfig) (built *BuiltGrowthPrefix, err error) {
	if err = validateGrowthFixture(fixture); err != nil {
		return nil, growthWrap("invalid growth fixture", err)
	}
	prefix, ok := fixture.Prefix(prefixName)
	if !ok {
		return nil, errGrowthUnknownPrefix
	}
	if cfg.RecipeVersion != 2 && cfg.RecipeVersion != 4 {
		return nil, errGrowthUnsupportedRecipeVersion
	}
	if cfg.WorkDir == "" || cfg.Release == "" || len(cfg.CursorKey) < 32 || cfg.OpenPool == nil {
		return nil, fmt.Errorf("invalid growth build configuration")
	}
	docEmbedder, queryEmbedder, err := selectGrowthEmbedders(fixture, cfg)
	if err != nil {
		return nil, err
	}
	if cfg.Conn == nil {
		return nil, fmt.Errorf("growth database connection required")
	}
	workspace, err := createPrivateGrowthWorkspace(cfg.WorkDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(workspace)
		}
	}()
	parserTable, sourceFiles, err := GrowthParserTable(prefix.Editions)
	if err != nil {
		return nil, err
	}
	sourceDir, workDir, err := stageGrowthWorkspace(workspace, cfg.Release, prefix.Editions, sourceFiles, fixture.CalibrationCases, parserTable)
	if err != nil {
		return nil, err
	}
	if err = runGrowthBuild(ctx, workspace, cfg, sourceDir, workDir, parserTable, docEmbedder, queryEmbedder); err != nil {
		return nil, err
	}
	pool, err := cfg.OpenPool(ctx)
	if err != nil {
		return nil, growthWrap("open growth pool", err)
	}
	pairs, err := embedding.EmbeddedRegistry()
	if err != nil {
		return nil, err
	}
	engine, err := serve.Open(ctx, pool, queryEmbedder, serve.Options{
		Pair:        serve.PinWriter(pairs),
		ParserTable: parserTable,
		CursorKey:   append([]byte(nil), cfg.CursorKey...),
	})
	if err != nil {
		return nil, growthWrap("open growth engine", err)
	}
	if engine.Release() != cfg.Release {
		return nil, fmt.Errorf("opened release does not match built release")
	}
	var wantFamilies [][2]string
	if cfg.RecipeVersion == 4 {
		if wantFamilies, err = fixture.ExpectedFamilies(prefixName); err != nil {
			return nil, err
		}
	}
	decoded, err := verifyBuiltReleaseRow(ctx, pool, parserTable, cfg.Release, cfg.RecipeVersion, wantFamilies)
	if err != nil {
		return nil, err
	}
	if cfg.RecipeVersion == 4 && fixture.Embedder == GrowthEmbedderSynthetic {
		if err = requireGrowthRetrievalGroups(decoded.Families); err != nil {
			return nil, err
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
		workspace:     workspace,
	}, nil
}

func verifyBuiltReleaseRow(ctx context.Context, pool *pgxpool.Pool, table parse.Table, expectedRelease string, expectedVersion int, expectedFamilies [][2]string) (steprecipe.Retrieval, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return steprecipe.Retrieval{}, growthWrap("begin growth release row", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	row, err := readStoredRelease(ctx, tx, table, releaserow.Recipes)
	if err != nil {
		return steprecipe.Retrieval{}, growthWrap("read growth release row", err)
	}
	return checkGrowthRow(row, expectedRelease, expectedVersion, expectedFamilies)
}

func checkGrowthRow(row *releaserow.Row, expectedRelease string, expectedVersion int, expectedFamilies [][2]string) (steprecipe.Retrieval, error) {
	if row.Rel != expectedRelease {
		return steprecipe.Retrieval{}, fmt.Errorf("release row does not match expected release")
	}
	decoded := row.Index.Retrieval
	if decoded.Version != expectedVersion || decoded.Status != "measured" {
		return steprecipe.Retrieval{}, fmt.Errorf("unexpected growth retrieval recipe state")
	}
	if expectedVersion == 4 && !slices.Equal(decoded.Families, expectedFamilies) {
		return steprecipe.Retrieval{}, fmt.Errorf("growth families mismatch at open")
	}
	return decoded, nil
}

func selectGrowthEmbedders(fixture GrowthFixture, cfg GrowthBuildConfig) (build.Embedder, retrieval.Embedder, error) {
	if fixture.Embedder == GrowthEmbedderSynthetic {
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

func checkedNonSymlinkDir(dir string) (string, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return "", growthWrap("inspect growth directory", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("growth directory must be a real directory")
	}
	checked, err := build.CheckedDirectory(dir)
	if err != nil {
		return "", growthWrap("check growth directory", err)
	}
	return checked, nil
}

func createPrivateGrowthWorkspace(parent string) (string, error) {
	checkedParent, err := checkedNonSymlinkDir(parent)
	if err != nil {
		return "", err
	}
	workspace, err := os.MkdirTemp(checkedParent, "growth-stage-*")
	if err != nil {
		return "", growthWrap("create private growth workspace", err)
	}
	if err = os.Chmod(workspace, 0700); err != nil {
		return "", growthWrap("protect private growth workspace", err)
	}
	return checkedNonSymlinkDir(workspace)
}

func writeExclusiveNoFollow(root *os.Root, relPath string, data []byte) error {
	f, err := root.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return growthWrap("stage growth file", err)
	}
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return growthWrap("write growth file", err)
	}
	if err = f.Close(); err != nil {
		return growthWrap("close growth file", err)
	}
	return nil
}

func stageGrowthWorkspace(rootDir, release string, editions []GrowthEdition, sourceFiles map[string][]byte, calibration []GrowthCalibrationCase, table parse.Table) (string, string, error) {
	checkedRoot, err := checkedNonSymlinkDir(rootDir)
	if err != nil {
		return "", "", err
	}
	root, err := os.OpenRoot(checkedRoot)
	if err != nil {
		return "", "", growthWrap("open growth root", err)
	}
	defer func() { _ = root.Close() }()
	for _, dir := range []string{"source", "source/trachuan", "work", "sources"} {
		if err = root.Mkdir(dir, 0700); err != nil {
			return "", "", growthWrap("create growth directory", err)
		}
	}
	reg := registry.Registry{Frameworks: make([]registry.Framework, 0, len(editions))}
	var titleBuf bytes.Buffer
	titleWriter := csv.NewWriter(&titleBuf)
	if err = titleWriter.Write([]string{"code", "version", "citation", "title"}); err != nil {
		return "", "", growthWrap("write titles header", err)
	}
	for _, ed := range editions {
		name := growthSourceFileName(ed)
		raw := sourceFiles[name]
		if err = writeExclusiveNoFollow(root, "source/"+name, raw); err != nil {
			return "", "", err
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
			if err = titleWriter.Write([]string{ed.Code, ed.Version, c.Citation, c.Title}); err != nil {
				return "", "", growthWrap("write title row", err)
			}
		}
	}
	titleWriter.Flush()
	if err = titleWriter.Error(); err != nil {
		return "", "", growthWrap("flush titles csv", err)
	}
	regRaw, err := yaml.Marshal(reg)
	if err != nil {
		return "", "", growthWrap("encode growth registry", err)
	}
	if _, err = registry.ParseWithTable(bytes.NewReader(regRaw), table); err != nil {
		return "", "", growthWrap("validate growth registry", err)
	}
	if err = writeExclusiveNoFollow(root, "sources/frameworks.yaml", regRaw); err != nil {
		return "", "", err
	}
	if err = writeExclusiveNoFollow(root, "source/trachuan/titles.csv", titleBuf.Bytes()); err != nil {
		return "", "", err
	}
	if err = writeGrowthCalibrationFiles(root, release, calibration); err != nil {
		return "", "", err
	}
	return filepath.Join(checkedRoot, "source"), filepath.Join(checkedRoot, "work"), nil
}

func writeGrowthCalibrationFiles(root *os.Root, release string, calibration []GrowthCalibrationCase) error {
	var csvBuf bytes.Buffer
	w := csv.NewWriter(&csvBuf)
	if err := w.Write([]string{"id", "question", "framework_code", "version_label", "citation_norm", "expect_abstain", "notes", "adjudication", "reason", "expect_fail"}); err != nil {
		return growthWrap("write calibration header", err)
	}
	ids := make([]string, 0, len(calibration))
	for _, c := range calibration {
		ids = append(ids, c.ID)
		row := []string{c.ID, c.Question, c.Code, c.Version, c.Citation, "false", "", "accepted", "invented calibration", "false"}
		if c.Negative {
			row = []string{c.ID, c.Question, "absent", "", "", "true", "", "accepted", "invented calibration", "false"}
		}
		if err := w.Write(row); err != nil {
			return growthWrap("write calibration row", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return growthWrap("flush calibration csv", err)
	}
	csvBytes := csvBuf.Bytes()
	if err := writeExclusiveNoFollow(root, "source/trachuan/golden.csv", csvBytes); err != nil {
		return err
	}
	review := fmt.Sprintf("reviews:\n  - release: '%s'\n    reviewer: coordinator\n    date: '2099-01-01'\n    csv_sha256: %x\n    added: [%s]\n    rejected: []\n    retargeted: []\n    note: invented calibration\n", release, sha256.Sum256(csvBytes), strings.Join(ids, ", "))
	return writeExclusiveNoFollow(root, "source/trachuan/golden-review.yaml", []byte(review))
}

func growthBuildConfig(workspace string, cfg GrowthBuildConfig, sourceDir, workDir string) build.Config {
	tools := cfg.Tools
	return build.Config{
		SourceDir:     sourceDir,
		WorkDir:       workDir,
		RegistryPath:  filepath.Join(workspace, "sources", "frameworks.yaml"),
		FloorsPath:    filepath.Join(workspace, "sources", "frameworks-floors.yaml"),
		TempDir:       filepath.Join(workDir, "tmp"),
		PgDumpPath:    tools.PgDumpPath,
		PgDumpErr:     tools.PgDumpErr,
		PgRestorePath: tools.PgRestorePath,
		PgRestoreErr:  tools.PgRestoreErr,
		PDFInfoPath:   tools.PDFInfoPath,
		PDFInfoErr:    tools.PDFInfoErr,
		PDFToPPMPath:  tools.PDFToPPMPath,
		PDFToPPMErr:   tools.PDFToPPMErr,
	}
}

func runGrowthBuild(ctx context.Context, workspace string, cfg GrowthBuildConfig, sourceDir, workDir string, table parse.Table, docEmbedder build.Embedder, queryEmbedder retrieval.Embedder) error {
	calKey := append([]byte(nil), cfg.CursorKey...)
	opener := func(ctx context.Context, conn *pgx.Conn) (build.CalibrationEngine, func(), error) {
		pool, poolErr := cfg.OpenPool(ctx)
		if poolErr != nil {
			return nil, nil, poolErr
		}
		pairs, registryErr := embedding.EmbeddedRegistry()
		if registryErr != nil {
			return nil, nil, registryErr
		}
		engine, openErr := serve.Open(ctx, pool, queryEmbedder, serve.Options{Pair: serve.PinWriter(pairs), ParserTable: table, CursorKey: calKey})
		if openErr != nil {
			return nil, nil, openErr
		}
		return engine, func() {}, nil
	}
	opts := build.RunOptions{
		TrialRetrieval4: cfg.RecipeVersion == 4,
		ParserTable:     table,
		PDFRuntime:      growthPDFRuntime{},
		OCRCapture:      ocr.CaptureService{},
	}
	buildCfg := growthBuildConfig(workspace, cfg, sourceDir, workDir)
	if err := build.ProofBuildFixture(ctx, cfg.Release, buildCfg, cfg.Conn, docEmbedder, opts, opener); err != nil {
		return growthWrap("build growth prefix", err)
	}
	return nil
}
