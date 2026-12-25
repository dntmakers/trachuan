package build

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"danny.vn/trachuan/internal/pgrestore"
)

func filterRestoreList(list string) (string, error) {
	return filterRestoreListAllowing(list, nil)
}

func filterRestoreListAllowing(list string, functions map[string]bool) (string, error) {
	return pgrestore.FilterList(list, functions)
}

func pgRestore(ctx context.Context, cfg Config, dbName, dumpPath string) error {
	return pgRestoreFiltered(ctx, cfg, dbName, dumpPath, filterRestoreList)
}

func pgRestoreFiltered(ctx context.Context, cfg Config, dbName, dumpPath string, filter func(string) (string, error)) error {
	return pgRestoreFilteredChecked(ctx, cfg, dbName, dumpPath, filter, nil)
}

func RestoreFrameworksChecked(ctx context.Context, cfg Config, name, path, expected string) error {
	return restoreChecked(ctx, cfg, name, path, expected, -1, filterFrameworksRestoreList)
}

func restoreChecked(ctx context.Context, cfg Config, name, path, expected string, size int64, filter func(string) (string, error)) error {
	if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(name) || cfg.PgRestore == "" || path == "" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(expected) {
		return fmt.Errorf("invalid restore configuration")
	}
	check := func() error {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("dump changed")
		}
		f, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("inspect dump: %w", err)
		}
		defer func() { _ = f.Close() }()
		info, err = f.Stat()
		if err != nil || !info.Mode().IsRegular() || (size >= 0 && info.Size() != size) {
			return fmt.Errorf("dump changed")
		}
		sum := sha256.New()
		count, err := io.Copy(sum, f)
		if err != nil {
			return fmt.Errorf("read dump: %w", err)
		}
		if (size >= 0 && count != size) || fmt.Sprintf("%x", sum.Sum(nil)) != expected {
			return fmt.Errorf("dump changed")
		}
		return nil
	}
	return pgRestoreFilteredChecked(ctx, cfg, name, path, filter, check)
}

func pgRestoreFilteredChecked(ctx context.Context, cfg Config, dbName, dumpPath string, filter func(string) (string, error), check func() error) error {
	env, password, err := toolEnvironment(cfg.BuilderURL, dbName, cfg.TempDir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	listCmd := exec.CommandContext(ctx, cfg.PgRestore, "-l", dumpPath)
	listCmd.Env = env
	var list, stderr bytes.Buffer
	listCmd.Stdout, listCmd.Stderr = &list, &stderr
	if check != nil {
		if checkErr := check(); checkErr != nil {
			return checkErr
		}
	}
	err = listCmd.Run()
	if check != nil {
		if checkErr := check(); checkErr != nil {
			return checkErr
		}
	}
	if err != nil {
		return toolError("list corpus dump", err, stderr.String(), password, cfg.BuilderURL)
	}
	filtered, err := filter(list.String())
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, cfg.PgRestore, "--no-owner", "--no-privileges", "--exit-on-error", "--use-list", "/dev/stdin", "--dbname", dbName, dumpPath)
	cmd.Env, cmd.Stdin = env, strings.NewReader(filtered)
	stderr.Reset()
	cmd.Stderr = &stderr
	if check != nil {
		if checkErr := check(); checkErr != nil {
			return checkErr
		}
	}
	err = cmd.Run()
	if check != nil {
		if checkErr := check(); checkErr != nil {
			return checkErr
		}
	}
	if err != nil {
		return toolError("restore corpus database", err, stderr.String(), password, cfg.BuilderURL)
	}
	return nil
}
