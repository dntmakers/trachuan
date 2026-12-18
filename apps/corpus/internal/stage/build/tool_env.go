package build

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

func toolEnvironment(connection, tempDir string) ([]string, string, error) {
	conn, err := pgx.ParseConfig(connection)
	if err != nil {
		return nil, "", fmt.Errorf("parse builder connection: %w", err)
	}
	u, err := url.Parse(connection)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, "", fmt.Errorf("builder URL must be a PostgreSQL URL")
	}
	if tempDir != "" {
		if !filepath.IsAbs(tempDir) || filepath.Clean(tempDir) != tempDir {
			return nil, "", fmt.Errorf("temporary directory must be a clean absolute path")
		}
		info, statErr := os.Stat(tempDir)
		if statErr != nil || !info.IsDir() {
			return nil, "", fmt.Errorf("temporary directory unavailable")
		}
	}
	env := make([]string, 0, len(os.Environ())+9)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "PG") {
			continue
		}
		if tempDir != "" && strings.HasPrefix(entry, "TMPDIR=") {
			continue
		}
		env = append(env, entry)
	}
	if tempDir != "" {
		env = append(env, "TMPDIR="+tempDir)
	}
	env = append(env, "PGHOST="+conn.Host, "PGPORT="+strconv.Itoa(int(conn.Port)), "PGUSER="+conn.User, "PGPASSWORD="+conn.Password)
	if ssl := u.Query().Get("sslmode"); ssl != "" {
		env = append(env, "PGSSLMODE="+ssl)
	}
	return env, conn.Password, nil
}
