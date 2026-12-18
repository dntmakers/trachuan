package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestFrameworkChildEnv_SetsTempDirWithoutMutatingParent(t *testing.T) {
	root := t.TempDir()
	work, err := build.CheckedDirectory(filepath.Join(root, "work"))
	require.NoError(t, err)
	origTmp := os.Getenv("TMPDIR")
	environ := []string{"TMPDIR=/unrelated/parent/tmp", "FRAMEWORKS_WORK_DIR=" + work, "OTHER=1"}
	env := frameworkChildEnv([]string{"build", "20990101"}, environ, work, "token")
	wantTmp := "TMPDIR=" + filepath.Join(work, "tmp")
	var found []string
	for _, entry := range env {
		if strings.HasPrefix(entry, "TMPDIR=") {
			found = append(found, entry)
		}
	}
	require.Equal(t, []string{wantTmp}, found)
	require.Equal(t, origTmp, os.Getenv("TMPDIR"))
}

func TestFrameworkDatabase_UsesConfigPgRestoreNotEnv(t *testing.T) {
	cfg := build.Config{
		BuilderDatabaseURL: "postgres://builder:secret@127.0.0.1:5432/postgres?sslmode=disable",
		BuilderTemplate:    "invented_template",
		PgDumpPath:         "/explicit/pg_dump",
		PgRestorePath:      "/explicit/pg_restore",
		QueryEmbedderURL:   "http://127.0.0.1:18091",
		TempDir:            "/explicit/tmp",
	}
	t.Setenv("CORPUS_PG_DUMP", "/wrong/env/pg_dump")
	t.Setenv("CORPUS_PG_RESTORE", "/wrong/env/pg_restore")
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", "postgres://wrong@127.0.0.1:9999/wrong")
	t.Setenv("CORPUS_BUILDER_TEMPLATE", "wrong_template")
	t.Setenv("CORPUS_QUERY_EMBEDDER_URL", "http://127.0.0.1:19999")
	db := newFrameworkDatabaseWithConfig(parse.Default(), cfg)
	require.Equal(t, cfg.BuilderDatabaseURL, db.cfg.BuilderURL)
	require.Equal(t, cfg.BuilderTemplate, db.cfg.Template)
	require.Equal(t, "/explicit/pg_dump", db.cfg.PgDump)
	require.Equal(t, "/explicit/pg_restore", db.cfg.PgRestore)
	require.Equal(t, "/explicit/tmp", db.cfg.TempDir)
	require.Equal(t, "http://127.0.0.1:18091", db.queryURL)
}

func TestFrameworkChildEnv_PassesCanonicalBuilderURLAndStripsPGVars(t *testing.T) {
	root := t.TempDir()
	work, err := build.CheckedDirectory(filepath.Join(root, "work"))
	require.NoError(t, err)
	t.Setenv("PGPORT", "5439")
	t.Setenv("PGUSER", "edgeuser")
	t.Setenv("PGPASSWORD", "edgesec")
	t.Setenv("PGSSLMODE", "disable")
	environ := []string{
		"CORPUS_BUILDER_DATABASE_URL=postgres://127.0.0.1/postgres",
		"PGPORT=5439",
		"PGUSER=edgeuser",
		"PGPASSWORD=edgesec",
		"PGSSLMODE=disable",
		"PGDATABASE=conflictdb",
		"FRAMEWORKS_WORK_DIR=" + work,
	}
	env := frameworkChildEnv([]string{"build", "20990101"}, environ, work, "token")
	var gotURL string
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok {
			require.False(t, strings.HasPrefix(k, "PG"), "child inherited %s", k)
			if k == "CORPUS_BUILDER_DATABASE_URL" {
				gotURL = v
			}
		}
	}
	require.Equal(t, "postgres://edgeuser:edgesec@127.0.0.1:5439/postgres?sslmode=disable", gotURL)
	t.Setenv("PGPORT", "6543")
	t.Setenv("PGUSER", "conflict")
	t.Setenv("PGSSLMODE", "require")
	parsed, err := pgx.ParseConfig(gotURL)
	require.NoError(t, err)
	require.Equal(t, uint16(5439), parsed.Port)
	require.Equal(t, "edgeuser", parsed.User)
}

func TestFrameworkDatabase_MissingToolReturnsConfigError(t *testing.T) {
	dumpErr := errors.New("edge pg_dump lookup failed")
	restoreErr := errors.New("edge pg_restore lookup failed")
	cfg := build.Config{
		BuilderDatabaseURL: "postgres://builder:secret@127.0.0.1:5432/postgres?sslmode=disable",
		PgDumpErr:          dumpErr,
		PgRestoreErr:       restoreErr,
		TempDir:            t.TempDir(),
	}
	db := newFrameworkDatabaseWithConfig(parse.Default(), cfg)
	require.Empty(t, db.cfg.PgDump)
	require.Empty(t, db.cfg.PgRestore)
	req := build.DatabaseRequest{
		WorkDir: cfg.TempDir,
		TempDir: cfg.TempDir,
		Rel:     "20990101",
		RunID:   "run1",
		Runtime: map[string]string{"go": "go1.26", "golang.org/x/text": "v0.1"},
	}
	err := db.Build(context.Background(), req, func(context.Context, *pgx.Conn) error { return nil })
	require.ErrorIs(t, err, dumpErr)

	err = db.restore(context.Background(), req, "_eval", false, func(context.Context, *pgx.Conn) error { return nil })
	require.ErrorIs(t, err, restoreErr)
}

func TestRunFrameworksOCR_UsesDispatcherConfigNotEnv(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	envSource := filepath.Join(root, "env-src")
	envWork := filepath.Join(root, "env-work")
	require.NoError(t, os.MkdirAll(envSource, 0700))
	require.NoError(t, os.MkdirAll(envWork, 0700))
	t.Setenv("FRAMEWORKS_SOURCE_DIR", envSource)
	t.Setenv("FRAMEWORKS_WORK_DIR", envWork)

	cfgErr := errors.New("dispatcher config failure")
	deps := frameworkBuildDeps{
		table:     parse.Default(),
		configErr: cfgErr,
	}
	var out, errout bytes.Buffer
	ctx := context.WithValue(context.Background(), frameworksChildKey{}, frameworksChild{
		gate:  output.New(&out, &errout, false),
		close: func() {},
	})
	status := runFrameworksWithDeps(ctx, []string{"ocr", "acceptance", "example", "1"}, &out, &errout, deps)
	require.Equal(t, 1, status)
	require.Contains(t, errout.String(), cfgErr.Error())
}
