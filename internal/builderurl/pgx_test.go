package builderurl

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConnConfig_UsesOnlyCanonicalValuesUnderConflictingEnv(t *testing.T) {
	isolatePGEnv(t)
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

func TestConnConfig_RefusesNonCanonical(t *testing.T) {
	isolatePGEnv(t)
	for _, raw := range []string{"", "postgres://u:p@127.0.0.1/db?sslmode=disable", "postgres://u@127.0.0.1:5432/db?sslmode=disable", "postgres://u:p@127.0.0.1:5432/db"} {
		_, err := ConnConfig(raw)
		require.Error(t, err, raw)
		_, err = PoolConfig(raw)
		require.Error(t, err, raw)
	}
}
