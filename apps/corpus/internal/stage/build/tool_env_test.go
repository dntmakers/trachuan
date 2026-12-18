package build

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/builderurl"
	"github.com/stretchr/testify/require"
)

func TestTools_SetChildTMPDIRFromConfig(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	parentTmp := filepath.Join(base, "parent-tmp")
	childTmp := filepath.Join(base, "child-tmp")
	for _, dir := range []string{parentTmp, childTmp} {
		require.NoError(t, os.Mkdir(dir, 0700))
	}
	t.Setenv("TMPDIR", parentTmp)

	dumpSeen := filepath.Join(base, "dump-tmpdir")
	dumpScript := filepath.Join(base, "pg_dump")
	dumpBody := fmt.Sprintf("#!/bin/sh\nprintf '%%s' \"$TMPDIR\" > %q\n", dumpSeen)
	require.NoError(t, os.WriteFile(dumpScript, []byte(dumpBody), 0700))

	listSeen := filepath.Join(base, "list-tmpdir")
	restoreSeen := filepath.Join(base, "restore-tmpdir")
	restoreScript := filepath.Join(base, "pg_restore")
	restoreBody := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -l ]; then\n printf '%%s' \"$TMPDIR\" > %q\n printf '1; 0 0 FUNCTION public check_version_insert() builder\\n'\nelse\n cat >/dev/null\n printf '%%s' \"$TMPDIR\" > %q\nfi\n", listSeen, restoreSeen)
	require.NoError(t, os.WriteFile(restoreScript, []byte(restoreBody), 0700))

	dumpFile := filepath.Join(base, "frameworks.dump")
	dumpContent := []byte("invented dump")
	require.NoError(t, os.WriteFile(dumpFile, dumpContent, 0600))
	dumpHash := fmt.Sprintf("%x", sha256.Sum256(dumpContent))

	cfg := Config{
		BuilderURL: "postgres://builder:secret@127.0.0.1:5432/postgres?sslmode=disable",
		PgDump:     dumpScript,
		PgRestore:  restoreScript,
		TempDir:    childTmp,
	}
	require.NoError(t, DumpDatabase(context.Background(), cfg, "frameworks_20990101", dumpFile))
	require.NoError(t, RestoreFrameworksChecked(context.Background(), cfg, "frameworks_20990101_eval", dumpFile, dumpHash))

	for _, file := range []string{dumpSeen, listSeen, restoreSeen} {
		got, readErr := os.ReadFile(file)
		require.NoError(t, readErr)
		require.Equal(t, childTmp, string(got), filepath.Base(file))
	}
	require.Equal(t, parentTmp, os.Getenv("TMPDIR"))
}

func TestToolEnvironment_MatchesPgxUnderConflictingParentPGVars(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	childTmp := filepath.Join(base, "child-tmp")
	require.NoError(t, os.Mkdir(childTmp, 0700))

	t.Setenv("PGPORT", "5439")
	t.Setenv("PGUSER", "edgeuser")
	t.Setenv("PGPASSWORD", "edgesec")
	t.Setenv("PGSSLMODE", "disable")
	canon, err := builderurl.Canonical("postgres://127.0.0.1/postgres")
	require.NoError(t, err)

	t.Setenv("PGHOST", "192.0.2.1")
	t.Setenv("PGPORT", "6543")
	t.Setenv("PGUSER", "conflictuser")
	t.Setenv("PGPASSWORD", "conflictpass")
	t.Setenv("PGSSLMODE", "require")
	t.Setenv("PGDATABASE", "conflictdb")

	parsed, err := builderurl.ConnConfig(canon)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Host)
	require.Equal(t, uint16(5439), parsed.Port)
	require.Equal(t, "edgeuser", parsed.User)
	require.Equal(t, "edgesec", parsed.Password)
	require.Equal(t, "postgres", parsed.Database)

	dumpEnvFile := filepath.Join(base, "dump.env")
	dumpScript := filepath.Join(base, "pg_dump")
	require.NoError(t, os.WriteFile(dumpScript, []byte(fmt.Sprintf("#!/bin/sh\nenv > %q\n", dumpEnvFile)), 0700))

	restoreEnvFile := filepath.Join(base, "restore.env")
	restoreScript := filepath.Join(base, "pg_restore")
	restoreBody := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -l ]; then\n printf '1; 0 0 FUNCTION public check_version_insert() builder\\n'\nelse\n cat >/dev/null\n env > %q\nfi\n", restoreEnvFile)
	require.NoError(t, os.WriteFile(restoreScript, []byte(restoreBody), 0700))

	dumpFile := filepath.Join(base, "frameworks.dump")
	dumpContent := []byte("invented dump")
	require.NoError(t, os.WriteFile(dumpFile, dumpContent, 0600))
	dumpHash := fmt.Sprintf("%x", sha256.Sum256(dumpContent))

	cfg := Config{BuilderURL: canon, PgDump: dumpScript, PgRestore: restoreScript, TempDir: childTmp}
	require.NoError(t, DumpDatabase(context.Background(), cfg, "frameworks_20990101", dumpFile))
	require.NoError(t, RestoreFrameworksChecked(context.Background(), cfg, "frameworks_20990101_eval", dumpFile, dumpHash))

	for _, tc := range []struct {
		file, db string
	}{
		{dumpEnvFile, "frameworks_20990101"},
		{restoreEnvFile, "frameworks_20990101_eval"},
	} {
		raw, readErr := os.ReadFile(tc.file)
		require.NoError(t, readErr)
		got := map[string]string{}
		for _, line := range strings.Split(string(raw), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok && strings.HasPrefix(k, "PG") {
				got[k] = v
			}
		}
		require.Equal(t, map[string]string{
			"PGHOST":     "127.0.0.1",
			"PGPORT":     "5439",
			"PGUSER":     "edgeuser",
			"PGDATABASE": tc.db,
			"PGPASSWORD": "edgesec",
			"PGSSLMODE":  "disable",
		}, got, filepath.Base(tc.file))
	}
}

func TestToolEnvironment_RefusesPGSettingsPgxAndLibpqReadOutsideTheURL(t *testing.T) {
	canon := "postgres://edgeuser:edgesec@127.0.0.1:5439/postgres?sslmode=disable"
	for _, name := range []string{"PGSERVICE", "PGPASSFILE", "PGSSLROOTCERT", "PGAPPNAME"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "/nonexistent/value")
			_, _, err := toolEnvironment(canon, "", "")
			require.Error(t, err)
		})
	}
}
