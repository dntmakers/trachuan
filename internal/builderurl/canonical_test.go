package builderurl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

var pgEnvNames = []string{
	"PGHOST", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGPASSFILE", "PGAPPNAME", "PGCONNECT_TIMEOUT", "PGSSLMODE",
	"PGSSLKEY", "PGSSLCERT", "PGSSLCERTMODE", "PGSSLSNI", "PGSSLROOTCERT", "PGSSLPASSWORD", "PGSSLNEGOTIATION",
	"PGTARGETSESSIONATTRS", "PGSERVICE", "PGSERVICEFILE", "PGTZ", "PGOPTIONS", "PGMINPROTOCOLVERSION", "PGMAXPROTOCOLVERSION",
	"PGCHANNELBINDING", "PGREQUIREAUTH",
}

func clearPGEnv(t *testing.T) {
	t.Helper()
	for _, name := range pgEnvNames {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}
}

func TestCanonical_FillsEdgeDefaultsOnceAndIsIdempotent(t *testing.T) {
	clearPGEnv(t)
	t.Setenv("PGPORT", "5439")
	t.Setenv("PGUSER", "edgeuser")
	t.Setenv("PGPASSWORD", "edgesec")
	t.Setenv("PGSSLMODE", "require")

	canon, err := Canonical("postgres://127.0.0.1/postgres")
	require.NoError(t, err)
	require.Equal(t, "postgres://edgeuser:edgesec@127.0.0.1:5439/postgres?sslmode=require", canon)

	t.Setenv("PGPORT", "6543")
	t.Setenv("PGUSER", "otheruser")
	t.Setenv("PGPASSWORD", "othersec")
	t.Setenv("PGSSLMODE", "disable")
	again, err := Canonical(canon)
	require.NoError(t, err)
	require.Equal(t, canon, again)

	t.Setenv("PGSSLMODE", "")
	defaultSSL, err := Canonical("postgres://127.0.0.1/postgres")
	require.NoError(t, err)
	require.Equal(t, "postgres://otheruser:othersec@127.0.0.1:6543/postgres?sslmode=prefer", defaultSSL)
}

func TestCanonical_Forms(t *testing.T) {
	clearPGEnv(t)
	for _, tc := range []struct{ raw, want string }{
		{"postgresql://u:p@localhost:5432/db?sslmode=disable", "postgres://u:p@localhost:5432/db?sslmode=disable"},
		{"postgres://u:p@[::1]:5433/db?sslmode=disable", "postgres://u:p@[::1]:5433/db?sslmode=disable"},
		{"postgres://u:p@/db?host=/private/tmp&port=5434&sslmode=disable", "postgres://u:p@/db?host=%2Fprivate%2Ftmp&port=5434&sslmode=disable"},
		{"postgres://u:p@127.0.0.1:5432?sslmode=disable", "postgres://u:p@127.0.0.1:5432/u?sslmode=disable"},
		{"postgres://u:p@127.0.0.1:5432/db?sslmode=disable&application_name=builder", "postgres://u:p@127.0.0.1:5432/db?application_name=builder&sslmode=disable"},
	} {
		got, err := Canonical(tc.raw)
		require.NoError(t, err, tc.raw)
		require.Equal(t, tc.want, got, tc.raw)
		parts, err := Parse(got)
		require.NoError(t, err, got)
		require.NotZero(t, parts.Port, got)
	}
}

func TestCanonical_Refusals(t *testing.T) {
	clearPGEnv(t)
	for _, bad := range []string{
		"",
		"mysql://u:p@127.0.0.1:3306/db",
		"postgres://u:p@127.0.0.1:5432,127.0.0.1:5433/postgres",
		"postgres://u:p@/postgres?host=127.0.0.1,127.0.0.1",
		"postgres://u:p@127.0.0.1:5432/postgres?service=foo",
		"postgres://u:p@127.0.0.1:5432/postgres?servicefile=/tmp/svc",
		"postgres://u:p@127.0.0.1:5432/postgres?passfile=/tmp/pgpass",
		"postgres://u:p@127.0.0.1:5432/postgres?sslmode=bogus",
		"postgres://u:p@127.0.0.1:5432/postgres?sslmode=",
		"postgres://u:p@127.0.0.1:5432/postgres?SSLMode=require",
		"postgres://u:p@127.0.0.1:5432/postgres?SSLMODE=require",
		"postgres://u:p@127.0.0.1:5432/postgres?Application_Name=x&sslmode=disable",
		"postgres://u:@127.0.0.1:5432/postgres?sslmode=disable",
		"postgres://u@127.0.0.1:5432/postgres?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/a/b?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/a%2Fb?sslmode=disable",
	} {
		_, err := Canonical(bad)
		require.Error(t, err, bad)
	}
}

func TestCanonical_RefusesMissingPasswordWithoutReadingPasswordFiles(t *testing.T) {
	clearPGEnv(t)
	home := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(home, ".pgpass"), []byte("*:*:*:*:filesecret\n"), 0o600))
	t.Setenv("HOME", home)
	_, err := Canonical("postgres://u@127.0.0.1:5432/db?sslmode=disable")
	require.Error(t, err)
	_, err = Canonical("postgres://u:@127.0.0.1:5432/db?sslmode=disable")
	require.Error(t, err)
	t.Setenv("PGPASSWORD", "envsec")
	got, err := Canonical("postgres://u@127.0.0.1:5432/db?sslmode=disable")
	require.NoError(t, err)
	require.Equal(t, "postgres://u:envsec@127.0.0.1:5432/db?sslmode=disable", got)
}

func TestCanonical_RefusesExplicitEmptyPasswordEvenWhenEnvironmentSuppliesOne(t *testing.T) {
	clearPGEnv(t)
	t.Setenv("PGPASSWORD", "envsec")
	for _, raw := range []string{
		"postgres://u:@127.0.0.1:5432/db?sslmode=disable",
		"postgres://u@127.0.0.1:5432/db?sslmode=disable&password=",
		"postgres://u:p@127.0.0.1:5432/db?sslmode=disable&password=",
		"postgres://u:@127.0.0.1/db",
	} {
		_, err := Canonical(raw)
		require.Error(t, err, raw)
	}
}
