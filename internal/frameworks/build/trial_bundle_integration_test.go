//go:build integration

package build

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const trialBundleScript = `import os, shutil, sys
from pathlib import Path
sys.path.insert(0, sys.argv[1])
from frameworks_manifest import document
from frameworks_upload import SOURCES, run
from frameworks_verified import verified_release, row_sha256, signable
from repositories import listed
base, objects = Path(sys.argv[2]), Path(sys.argv[3])
paths = {key: base / path for key, path in SOURCES.items()}
with verified_release(base.name, paths) as (facts, _):
    document(listed()[0], '0' * 40, 1, base.name, facts)
    if facts.retrieval_recipe['version'] != 4 or not facts.dump_recipes_plain or facts.dump_projection_sha256 != row_sha256(facts.row):
        raise AssertionError('trial projection mismatch')
for key, path in paths.items():
    shutil.copyfile(path, objects / key)
env = {'VERIFIED_DUMP_SHA256': facts.dump_sha256, 'VERIFIED_SCHEMA_VERSION': str(facts.row['schema_version']),
       'VERIFIED_ROW_SHA256': facts.dump_projection_sha256, 'VERIFIED_RECIPES_PLAIN': '1'}
os.environ['OCI_S3_ENDPOINT'] = 'https://example.invalid'
for name, check in [('sign', lambda: signable(base.name, facts.report_sha256, objects, env)),
                    ('upload', lambda: run(base.name, True, listed()[0]))]:
    try:
        check()
    except ValueError as err:
        if 'not signable' not in str(err):
            raise
    else:
        raise AssertionError(name + ' preflight accepted the trial')
`

func checkTrialBundle(t *testing.T, deploy, base string, conn *pgx.Conn) {
	t.Helper()
	row, err := releaserow.Read(t.Context(), conn, parse.Default(), releaserow.Metadata)
	require.NoError(t, err)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(row.JSON, &fields))
	var extensions json.RawMessage
	require.NoError(t, conn.QueryRow(t.Context(), `SELECT jsonb_object_agg(extname,extversion) FROM pg_extension WHERE extname<>'plpgsql'`).Scan(&extensions))
	fields["extensions"] = extensions
	data, err := json.Marshal(fields)
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Join(base, "release"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(base, "release/release.json"), data, 0600))
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", trialBundleScript, deploy, base, t.TempDir())
	cmd.Env = append(os.Environ(), "CORPUS_PG_RESTORE="+pgClient("pg_restore", "CORPUS_PG_RESTORE"))
	out, err := cmd.CombinedOutput()
	if signerVerdict(t, deploy, buildSchemaVersion, buildSchemaVersion) != "ok" {
		require.Error(t, err)
		require.Contains(t, string(out), "invalid frameworks parse recipe")
		return
	}
	require.NoError(t, err, "%s", out)
}
