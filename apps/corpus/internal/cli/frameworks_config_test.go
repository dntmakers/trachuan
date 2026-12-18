package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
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
		BuilderDatabaseURL: "postgres://builder@127.0.0.1:5432/postgres",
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
