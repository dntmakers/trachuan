package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"danny.vn/trachuan/internal/builderurl"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sys/unix"
)

func validFrameworksRelease(rel string) bool {
	return regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`).MatchString(rel)
}

func runFrameworksReleaseRow(ctx context.Context, rel string, stderr io.Writer, cfg build.Config, cfgErr error) int {
	if cfgErr != nil {
		_, _ = fmt.Fprintln(stderr, cfgErr)
		return 1
	}
	return runFrameworksReleaseRowWith(ctx, rel, cfg.WorkDir, stderr, func(ctx context.Context, rel, snapshotHash string) ([]byte, error) {
		if cfg.BuilderDatabaseErr != nil {
			return nil, cfg.BuilderDatabaseErr
		}
		return readFrameworksReleaseRow(ctx, cfg.BuilderDatabaseURL, rel, snapshotHash)
	})
}

func runFrameworksReleaseRowWith(ctx context.Context, rel, work string, stderr io.Writer, load func(context.Context, string, string) ([]byte, error)) int {
	fail := func(code int, err error) int { _, _ = fmt.Fprintln(stderr, err); return code }
	if !validFrameworksRelease(rel) {
		return fail(2, errors.New("invalid frameworks release"))
	}
	if work == "" {
		return fail(1, errors.New("FRAMEWORKS_WORK_DIR is required"))
	}
	work, err := build.CheckedDirectory(work)
	if err != nil {
		return fail(1, err)
	}
	if err = build.CheckReleaseEntry(work, rel); err != nil {
		return fail(1, errors.New("invalid frameworks release directory"))
	}
	directories := []string{rel, filepath.Join(rel, "release")}
	for _, dir := range directories {
		if _, err = build.CheckedDirectory(filepath.Join(work, dir)); err != nil {
			return fail(1, err)
		}
	}
	root, err := os.OpenRoot(work)
	if err != nil {
		return fail(1, errors.New("open frameworks work directory failed"))
	}
	defer func() { _ = root.Close() }()
	base, lock, err := build.OpenRelease(work, rel, false)
	if err != nil {
		return fail(1, errors.New("open frameworks release lock failed"))
	}
	defer func() { _ = lock.Close() }()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fail(1, errors.New("frameworks release locked"))
	}
	snapshotHash, err := build.CheckSignableMode(base)
	if err != nil {
		return fail(1, errors.New("frameworks release mode is not signable"))
	}
	data, err := load(ctx, rel, snapshotHash)
	if err != nil {
		return fail(1, err)
	}
	outputDir := filepath.Join(rel, "release")
	if err = root.Mkdir(outputDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return fail(1, errors.New("create frameworks release directory failed"))
	}
	info, statErr := root.Lstat(outputDir)
	if statErr != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return fail(1, errors.New("frameworks release directory must be private"))
	}
	path := filepath.Join(rel, "release", "release.json")
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fail(1, errors.New("create frameworks release output failed"))
	}
	_, writeErr := file.Write(append(data, '\n'))
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = root.Remove(path)
		return fail(1, errors.New("write frameworks release output failed"))
	}
	return 0
}

func frameworksReleaseRowConfig(builderURL, rel string) (*pgxpool.Config, error) {
	if !validFrameworksRelease(rel) {
		return nil, errors.New("invalid frameworks release")
	}
	if err := localFrameworkDatabase(builderURL); err != nil {
		return nil, err
	}
	cfg, err := builderurl.PoolConfig(builderURL)
	if err != nil {
		return nil, errors.New("invalid frameworks builder URL")
	}
	cfg.ConnConfig.Database = "frameworks_" + rel
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.MaxConns = 1
	return cfg, nil
}

func readFrameworksReleaseRow(ctx context.Context, builderURL, rel, snapshotHash string) ([]byte, error) {
	if snapshotHash == "" {
		return nil, errors.New("invalid snapshot binding")
	}
	cfg, err := frameworksReleaseRowConfig(builderURL, rel)
	if err != nil {
		return nil, err
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("open frameworks release metadata failed")
	}
	defer db.Close()
	release, err := releaserow.Read(ctx, db, parse.Default(), releaserow.Metadata)
	if err != nil {
		return nil, errors.New("read frameworks release metadata failed")
	}
	if release.Rel != rel {
		return nil, errors.New("frameworks release metadata identity mismatch")
	}
	var row map[string]json.RawMessage
	if json.Unmarshal(release.JSON, &row) != nil {
		return nil, errors.New("decode frameworks release metadata failed")
	}
	var inputHash string
	if json.Unmarshal(row["parse_input_hash"], &inputHash) != nil || inputHash != snapshotHash ||
		release.Index.Retrieval.Version != build.OrdinaryRetrievalVersion() || release.Index.Dense != steprecipe.Dense() {
		return nil, errors.New("frameworks release snapshot binding mismatch")
	}
	rows, err := db.Query(ctx, `SELECT extname,extversion FROM pg_extension WHERE extname<>'plpgsql' ORDER BY extname`)
	if err != nil {
		return nil, errors.New("read frameworks release extensions failed")
	}
	defer rows.Close()
	extensions := map[string]string{}
	for rows.Next() {
		var name, version string
		if err = rows.Scan(&name, &version); err != nil {
			return nil, errors.New("read frameworks release extension failed")
		}
		extensions[name] = version
	}
	if rows.Err() != nil {
		return nil, errors.New("read frameworks release extensions failed")
	}
	row["extensions"], err = json.Marshal(extensions)
	if err != nil {
		return nil, fmt.Errorf("encode frameworks extensions: %w", err)
	}
	data, err := json.Marshal(row)
	if err != nil {
		return nil, fmt.Errorf("encode frameworks release metadata: %w", err)
	}
	return data, nil
}
