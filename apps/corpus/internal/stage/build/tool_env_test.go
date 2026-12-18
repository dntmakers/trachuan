package build

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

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
		BuilderURL: "postgres://builder@127.0.0.1/postgres?sslmode=disable",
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
