package builderurl

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConnConfig_UsesOnlyCanonicalValuesUnderConflictingEnv(t *testing.T) {
	clearPGEnv(t)
	raw := "postgres://edgeuser:edgesec@127.0.0.1:5439/postgres?sslmode=disable"
	t.Setenv("PGHOST", "192.0.2.1")
	t.Setenv("PGPORT", "6543")
	t.Setenv("PGUSER", "conflict")
	t.Setenv("PGPASSWORD", "conflict")
	t.Setenv("PGDATABASE", "conflict")
	t.Setenv("PGSSLMODE", "require")

	conn, err := ConnConfig(raw)
	require.NoError(t, err)
	pool, err := PoolConfig(raw)
	require.NoError(t, err)
	for _, cfg := range []struct {
		host, user, password, database string
		port                           uint16
		tls                            bool
	}{
		{conn.Host, conn.User, conn.Password, conn.Database, conn.Port, conn.TLSConfig != nil},
		{pool.ConnConfig.Host, pool.ConnConfig.User, pool.ConnConfig.Password, pool.ConnConfig.Database, pool.ConnConfig.Port, pool.ConnConfig.TLSConfig != nil},
	} {
		require.Equal(t, "127.0.0.1", cfg.host)
		require.Equal(t, uint16(5439), cfg.port)
		require.Equal(t, "edgeuser", cfg.user)
		require.Equal(t, "edgesec", cfg.password)
		require.Equal(t, "postgres", cfg.database)
		require.False(t, cfg.tls)
	}

	conn.Database = "frameworks_20990101"
	fromConn, err := PoolConfigFromConn(conn)
	require.NoError(t, err)
	require.Equal(t, "frameworks_20990101", fromConn.ConnConfig.Database)
	require.Equal(t, uint16(5439), fromConn.ConnConfig.Port)
}

func TestConfigs_RefuseEveryPGSettingPgxReadsOutsideTheCanonicalURL(t *testing.T) {
	raw := "postgres://edgeuser:edgesec@127.0.0.1:5439/postgres?sslmode=disable"
	for _, name := range pgEnvNames {
		switch name {
		case "PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE":
			continue
		}
		t.Run(name, func(t *testing.T) {
			clearPGEnv(t)
			t.Setenv("PGUSER", "edgeuser")
			t.Setenv("PGPASSWORD", "edgesec")
			t.Setenv(name, "/nonexistent/value")
			_, err := ConnConfig(raw)
			require.Error(t, err)
			_, err = PoolConfig(raw)
			require.Error(t, err)
			_, err = Canonical(raw)
			require.Error(t, err)
			_, err = Canonical("postgres://127.0.0.1:5439/postgres")
			require.Error(t, err)
		})
	}
}

func TestConfigs_RefuseServicePassfileAndSSLSettingFromEnvironment(t *testing.T) {
	raw := "postgres://edgeuser:edgesec@127.0.0.1:5439/postgres?sslmode=disable"
	for _, tc := range []struct{ name, value string }{
		{"PGSERVICE", "svc"},
		{"PGPASSFILE", "/tmp/pgpass"},
		{"PGSSLROOTCERT", "/tmp/root.crt"},
		{"PGSSLCERTMODE", ""},
	} {
		clearPGEnv(t)
		t.Setenv(tc.name, tc.value)
		_, err := ConnConfig(raw)
		require.Error(t, err, tc.name)
		_, err = PoolConfig(raw)
		require.Error(t, err, tc.name)
	}
}

func TestConfigs_CarryExactlyCanonicalValuesWhenNoOtherPGSettingIsSet(t *testing.T) {
	clearPGEnv(t)
	t.Setenv("PGHOST", "192.0.2.1")
	t.Setenv("PGPORT", "6543")
	t.Setenv("PGUSER", "conflict")
	t.Setenv("PGPASSWORD", "conflict")
	t.Setenv("PGDATABASE", "conflict")
	t.Setenv("PGSSLMODE", "require")
	conn, err := ConnConfig("postgres://edgeuser:edgesec@127.0.0.1:5439/postgres?sslmode=disable")
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", conn.Host)
	require.Equal(t, uint16(5439), conn.Port)
	require.Equal(t, "edgeuser", conn.User)
	require.Equal(t, "edgesec", conn.Password)
	require.Equal(t, "postgres", conn.Database)
	require.Nil(t, conn.TLSConfig)
	require.Empty(t, conn.RuntimeParams["application_name"])
	require.Empty(t, conn.Fallbacks)
}

func TestConnConfig_RefusesNonCanonical(t *testing.T) {
	clearPGEnv(t)
	for _, raw := range []string{"", "postgres://u:p@127.0.0.1/db?sslmode=disable", "postgres://u@127.0.0.1:5432/db?sslmode=disable", "postgres://u:p@127.0.0.1:5432/db"} {
		_, err := ConnConfig(raw)
		require.Error(t, err, raw)
		_, err = PoolConfig(raw)
		require.Error(t, err, raw)
	}
}
