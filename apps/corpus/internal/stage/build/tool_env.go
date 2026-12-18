package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/builderurl"
)

func toolEnvironment(connection, dbName, tempDir string) ([]string, string, error) {
	canonical, err := builderurl.Canonical(connection)
	if err != nil {
		return nil, "", err
	}
	parts, err := builderurl.Parse(canonical)
	if err != nil {
		return nil, "", err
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
	database := dbName
	if database == "" {
		database = parts.Database
	}
	env = append(env,
		"PGHOST="+parts.Host,
		"PGPORT="+strconv.Itoa(int(parts.Port)),
		"PGUSER="+parts.User,
		"PGDATABASE="+database,
		"PGPASSWORD="+parts.Password,
		"PGSSLMODE="+parts.SSLMode,
	)
	return env, parts.Password, nil
}
