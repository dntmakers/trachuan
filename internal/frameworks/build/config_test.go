package build

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func explicitFixture(t *testing.T, code, title, floorReviewer string) Config {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	work := filepath.Join(root, "work")
	sourcesDir := filepath.Join(root, "sources")
	tmpDir := filepath.Join(work, "custom-tmp")
	require.NoError(t, os.MkdirAll(filepath.Join(source, "trachuan"), 0700))
	require.NoError(t, os.MkdirAll(sourcesDir, 0700))
	require.NoError(t, os.MkdirAll(work, 0700))

	data := []byte(fmt.Sprintf(`{"catalog":{"groups":[{"id":"a","title":"Invented family %s","controls":[{"id":"a-1","title":"Invented title %s","parts":[{"prose":"Invented body for %s."}]}]}]}}`, code, code, code))
	name := code + ".json"
	require.NoError(t, os.WriteFile(filepath.Join(source, name), data, 0600))
	//nolint:misspell // Registry field names follow the schema.
	reg := fmt.Sprintf("frameworks:\n  - code: %s\n    version: v1\n    name: Invented %s\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 2\n    files:\n      - path: %s\n        sha256: %x\n        size: %d\n        role: catalog\n        format: oscal-json\n", code, code, name, sha256.Sum256(data), len(data))
	regPath := filepath.Join(sourcesDir, "frameworks.yaml")
	require.NoError(t, os.WriteFile(regPath, []byte(reg), 0600))
	floorsPath := ""
	if floorReviewer != "" {
		floorsPath = filepath.Join(sourcesDir, "frameworks-floors.yaml")
		floors := fmt.Sprintf("baselines:\n  - release: '20990101'\n    report_sha256: %s\n    reviewer: %s\n    date: '2099-01-01'\n    lower_floor_reason: ''\n    floors:\n      open:\n        recall_at_8: 0\n        mrr_at_8: 0\n      filtered:\n        recall_at_8: 0\n        mrr_at_8: 0\n      abstention_balanced_accuracy: 0\n", strings.Repeat("a", 64), floorReviewer)
		require.NoError(t, os.WriteFile(floorsPath, []byte(floors), 0600))
	}
	titles := fmt.Sprintf("code,version,citation,title\n%s,v1,A,%s family\n%s,v1,A-1,%s\n", code, title, code, title)
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "titles.csv"), []byte(titles), 0600))

	return Config{
		SourceDir:          source,
		WorkDir:            work,
		RegistryPath:       regPath,
		FloorsPath:         floorsPath,
		TempDir:            tmpDir,
		BuilderDatabaseURL: "postgres://builder:secret@127.0.0.1:5432/postgres?sslmode=disable",
		BuilderTemplate:    "invented_template",
		PgRestorePath:      "/invented/bin/pg_restore",
	}
}

func sortedEnviron() []string {
	env := os.Environ()
	slices.Sort(env)
	return env
}

func TestRunWithOptions_ConcurrentDistinctConfigs(t *testing.T) {
	cfgA := explicitFixture(t, "fw-one", "Alpha safeguard", "reviewer-alpha")
	cfgB := explicitFixture(t, "fw-two", "Beta safeguard", "reviewer-beta")

	t.Run("parallel", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			rel      string
			code     string
			reviewer string
			cfg      Config
		}{
			{"first", "20990101", "fw-one", "reviewer-alpha", cfgA},
			{"second", "20990102", "fw-two", "reviewer-beta", cfgB},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				opts := RunOptions{
					Config:            tc.cfg,
					ParserTable:       parse.Default(),
					OCRCapture:        &fakeCapture{},
					projectDownstream: syntheticDownstreamProjector,
					inspectRestored:   syntheticRestoredInspector,
				}
				var out bytes.Buffer
				require.NoError(t, RunWithOptions(t.Context(), tc.rel, &out, fakeEmbedder{}, fakeDatabase{}, opts))
				controls := readRows[Control](t, filepath.Join(tc.cfg.WorkDir, tc.rel, "parse", "controls.jsonl"))
				require.Len(t, controls, 2)
				for _, c := range controls {
					require.Equal(t, tc.code, c.Code)
				}
				floorsRaw, err := os.ReadFile(filepath.Join(tc.cfg.WorkDir, tc.rel, "snapshot", "sources", "frameworks-floors.yaml"))
				require.NoError(t, err)
				require.Contains(t, string(floorsRaw), tc.reviewer)
				require.DirExists(t, tc.cfg.TempDir)
			})
		}
	})

	require.NoDirExists(t, filepath.Join(cfgA.WorkDir, "20990102"))
	require.NoDirExists(t, filepath.Join(cfgB.WorkDir, "20990101"))
}

func TestRunWithOptions_DoesNotMutateEnvironment(t *testing.T) {
	cfg := explicitFixture(t, "fw-env", "Env safeguard", "")
	before := sortedEnviron()
	opts := RunOptions{
		Config:            cfg,
		ParserTable:       parse.Default(),
		OCRCapture:        &fakeCapture{},
		projectDownstream: syntheticDownstreamProjector,
		inspectRestored:   syntheticRestoredInspector,
	}
	require.NoError(t, RunWithOptions(t.Context(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts))
	after := sortedEnviron()
	require.Equal(t, before, after)
}

func TestRunWithOptions_ExplicitConfigIgnoresCwdAndEnv(t *testing.T) {
	cfg := explicitFixture(t, "fw-alpha", "Explicit safeguard", "reviewer-explicit")
	knowledgeBytes := []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-1", "synthetic explicit quote"))
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(cfg.RegistryPath), "vn-knowledge.yaml"), knowledgeBytes, 0600))

	decoy := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(decoy, "sources"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(decoy, "sources", "frameworks.yaml"), []byte("invalid: ["), 0600))
	t.Chdir(decoy)

	home := filepath.Join(decoy, "home")
	require.NoError(t, os.MkdirAll(filepath.Join(home, "Documents", "bogus"), 0700))
	t.Setenv("HOME", home)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", filepath.Join(home, "Documents", "bogus"))
	t.Setenv("FRAMEWORKS_WORK_DIR", filepath.Join(home, "Documents", "bogus"))
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", "postgres://wrong@127.0.0.1:9999/wrong")
	t.Setenv("CORPUS_BUILDER_TEMPLATE", "wrong_template")
	t.Setenv("CORPUS_PG_RESTORE", "/wrong/pg_restore")

	before := sortedEnviron()
	var gotRestoreCfg lawinput.RestoreConfig
	lawDir := t.TempDir()
	verified := syntheticLawRelease("vn", "20990101", []byte(`{"country":"vn","rel":"20990101"}`), []byte(`{"bundle":"invented"}`))
	opts := RunOptions{
		Config:            cfg,
		ParserTable:       parse.Default(),
		OCRCapture:        &fakeCapture{},
		projectDownstream: syntheticDownstreamProjector,
		inspectRestored:   syntheticRestoredInspector,
		LawReleases:       []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: lawDir}},
		law: lawRunOptions{
			verify: func(_ context.Context, _ lawinput.Selection) (verifiedLawInput, error) {
				return verified, nil
			},
			restore: func(_ context.Context, _ verifiedLawInput, targets []lawinput.Target, restoreCfg lawinput.RestoreConfig) (lawinput.Result, error) {
				gotRestoreCfg = restoreCfg
				return lawinput.Result{
					Release:       verified.release,
					ManifestBytes: verified.manifest,
					BundleBytes:   verified.bundle,
					Projection:    syntheticProjectionForTargets(targets),
				}, nil
			},
			verifySignature: func(_ context.Context, _ releaseverify.Kind, _, _ string, _, _ []byte) (*releaseverify.Result, error) {
				return syntheticLawVerifyResult(verified), nil
			},
		},
	}

	require.NoError(t, RunWithOptions(t.Context(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts))
	require.Equal(t, before, sortedEnviron())
	require.Equal(t, cfg.BuilderDatabaseURL, gotRestoreCfg.BuilderURL)
	require.Equal(t, cfg.BuilderTemplate, gotRestoreCfg.Template)
	require.Equal(t, cfg.PgRestorePath, gotRestoreCfg.PgRestore)
	realTmp, err := filepath.EvalSymlinks(cfg.TempDir)
	require.NoError(t, err)
	require.Equal(t, realTmp, gotRestoreCfg.TempDir)
}

func TestTitlesAndRegistry_WithExplicitConfig(t *testing.T) {
	cfg := explicitFixture(t, "fw-titles", "Initial title", "")
	emptyCwd := t.TempDir()
	t.Chdir(emptyCwd)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	t.Setenv("FRAMEWORKS_WORK_DIR", "")

	reg, err := SourceRegistryAt(cfg.RegistryPath, parse.Default())
	require.NoError(t, err)
	require.Len(t, reg.Frameworks, 1)
	require.Equal(t, "fw-titles", reg.Frameworks[0].Code)

	input := filepath.Join(t.TempDir(), "titles.csv")
	csvBody := strings.Join([]string{
		"framework_code,version_label,citation_norm,title",
		"fw-titles,v1,A,Updated family",
		"fw-titles,v1,A-1,Updated title",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(input, []byte(csvBody), 0600))

	before := sortedEnviron()
	require.NoError(t, ImportTitlesWithConfig(t.Context(), cfg, input, nil, parse.Default(), nil))
	require.NoError(t, CheckTitlesWithConfig(t.Context(), cfg, nil, parse.Default(), nil))
	require.Equal(t, before, sortedEnviron())
}

func TestConfigFromEnv_ResolvesRelativeExecutablesAndURLs(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	toolsDir := filepath.Join(root, "tools")
	require.NoError(t, os.MkdirAll(toolsDir, 0700))
	for _, name := range []string{"pg_dump", "pg_restore"} {
		require.NoError(t, os.WriteFile(filepath.Join(toolsDir, name), []byte("#!/bin/sh\nexit 0\n"), 0700))
	}
	t.Chdir(root)
	t.Setenv("CORPUS_PG_DUMP", "./tools/pg_dump")
	t.Setenv("CORPUS_PG_RESTORE", "./tools/pg_restore")
	t.Setenv("CORPUS_EMBEDDER_URL", "http://127.0.0.1:18092")
	t.Setenv("CORPUS_QUERY_EMBEDDER_URL", "http://127.0.0.1:18091")

	cfg, err := ConfigFromEnv()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(toolsDir, "pg_dump"), cfg.PgDumpPath)
	require.Equal(t, filepath.Join(toolsDir, "pg_restore"), cfg.PgRestorePath)
	require.Equal(t, "http://127.0.0.1:18092", cfg.EmbedderURL)
	require.Equal(t, "http://127.0.0.1:18091", cfg.QueryEmbedderURL)

	other := t.TempDir()
	t.Chdir(other)
	require.True(t, filepath.IsAbs(cfg.PgDumpPath))
	require.True(t, filepath.IsAbs(cfg.PgRestorePath))
	require.FileExists(t, cfg.PgRestorePath)
}

func TestConfigFromEnv_PopplerToolsKeepThePathHitAsFound(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	realDir := filepath.Join(root, "cellar")
	pathDir := filepath.Join(root, "bin")
	require.NoError(t, os.MkdirAll(realDir, 0700))
	require.NoError(t, os.MkdirAll(pathDir, 0700))
	for _, name := range []string{"pdfinfo", "pdftoppm", "pg_dump"} {
		require.NoError(t, os.WriteFile(filepath.Join(realDir, name), []byte("#!/bin/sh\nexit 0\n"), 0700))
		require.NoError(t, os.Symlink(filepath.Join(realDir, name), filepath.Join(pathDir, name)))
	}
	t.Setenv("PATH", pathDir)
	t.Setenv("CORPUS_PG_DUMP", "")
	t.Chdir(root)

	cfg, err := ConfigFromEnv()
	require.NoError(t, err)
	require.NoError(t, cfg.PDFInfoErr)
	require.NoError(t, cfg.PDFToPPMErr)
	require.Equal(t, filepath.Join(pathDir, "pdfinfo"), cfg.PDFInfoPath)
	require.Equal(t, filepath.Join(pathDir, "pdftoppm"), cfg.PDFToPPMPath)
	require.Equal(t, filepath.Join(realDir, "pg_dump"), cfg.PgDumpPath)
}

func TestRunStep_RequiresExplicitConfig(t *testing.T) {
	work := fixture(t)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	err := runStep(t.Context(), base, "snapshot", DatabaseRequest{WorkDir: work, Rel: "20990101", RunID: "invented"}, os.Getenv("FRAMEWORKS_SOURCE_DIR"), &bytes.Buffer{}, nil, nil, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}})
	require.Error(t, err)
}

func TestConfigFromEnv_SymlinkThenDotDotFollowsKernelOrder(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	realParent := filepath.Join(root, "real")
	realSub := filepath.Join(realParent, "sub")
	require.NoError(t, os.MkdirAll(realSub, 0700))
	kernelBin := filepath.Join(realParent, "pg_restore")
	lexicalBin := filepath.Join(root, "pg_restore")
	require.NoError(t, os.WriteFile(kernelBin, []byte("#!/bin/sh\nexit 0\n"), 0700))
	require.NoError(t, os.WriteFile(lexicalBin, []byte("#!/bin/sh\nexit 1\n"), 0700))
	require.NoError(t, os.Symlink(realSub, filepath.Join(root, "link")))

	t.Chdir(root)
	for _, value := range []string{"link/../pg_restore", filepath.Join(root, "link") + "/../pg_restore"} {
		t.Setenv("CORPUS_PG_RESTORE", value)
		cfg, cfgErr := ConfigFromEnv()
		require.NoError(t, cfgErr)
		require.NoError(t, cfg.PgRestoreErr)
		require.Equal(t, kernelBin, cfg.PgRestorePath, value)
	}
}

func TestConfigFromEnv_MissingToolFailsOnlyCommandThatNeedsIt(t *testing.T) {
	cfg := explicitFixture(t, "fw-missing", "Missing safeguard", "")
	t.Setenv("PATH", "")
	t.Setenv("CORPUS_PG_DUMP", "")
	t.Setenv("CORPUS_PG_RESTORE", "")
	t.Setenv("FRAMEWORKS_SOURCE_DIR", cfg.SourceDir)
	t.Setenv("FRAMEWORKS_WORK_DIR", cfg.WorkDir)
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", "")
	t.Chdir(filepath.Dir(filepath.Dir(cfg.RegistryPath)))

	edgeCfg, err := ConfigFromEnv()
	require.NoError(t, err)
	require.Empty(t, edgeCfg.PgDumpPath)
	require.Error(t, edgeCfg.PgDumpErr)
	require.Empty(t, edgeCfg.PgRestorePath)
	require.Error(t, edgeCfg.PgRestoreErr)
	require.Empty(t, edgeCfg.PDFInfoPath)
	require.Error(t, edgeCfg.PDFInfoErr)
	require.Empty(t, edgeCfg.PDFToPPMPath)
	require.Error(t, edgeCfg.PDFToPPMErr)

	prepared, err := PrepareConfig(edgeCfg)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, CheckLinks(t.Context(), &out, RunOptions{Config: prepared, ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}))

	_, err = lawRestoreConfig(prepared)
	require.NoError(t, err)
	_, err = restoreAfterToolCheck(nil, lawRestoreToolError(prepared))(t.Context(), nil, nil, lawinput.RestoreConfig{})
	require.ErrorIs(t, err, edgeCfg.PgRestoreErr)
}

func TestPrepareConfig_RefusesNonCanonicalBuilderURL(t *testing.T) {
	cfg := explicitFixture(t, "fw-url", "URL safeguard", "")
	for _, nonCanon := range []string{
		"postgres://builder@127.0.0.1/postgres",
		"postgres://builder:@127.0.0.1:5432/postgres?sslmode=disable",
		"postgres://builder@127.0.0.1:5432/postgres",
		"postgres://builder:secret@127.0.0.1:5432/postgres",
		"postgres://builder:secret@127.0.0.1:5432/postgres?service=x",
	} {
		bad := cfg
		bad.BuilderDatabaseURL = nonCanon
		_, err := PrepareConfig(bad)
		require.Error(t, err, nonCanon)
	}
	good := cfg
	good.BuilderDatabaseURL = "postgres://builder:secret@127.0.0.1:5432/postgres?sslmode=disable"
	_, err := PrepareConfig(good)
	require.NoError(t, err)
}
