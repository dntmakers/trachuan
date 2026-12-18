package lawreview

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/pgrestore"
	"github.com/jackc/pgx/v5"
)

func restoreSnapshot(ctx context.Context, cfg Config, path string, release Release, links []knowledge.ControlLawLink) (documents map[string]Document, result error) {
	endpoint, err := localBuilderConfig(ctx, cfg.BuilderURL)
	if err != nil {
		return nil, err
	}
	connection := endpoint.config
	adminConfig := connection.Copy()
	adminConfig.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, adminConfig)
	if err != nil {
		return nil, fmt.Errorf("connect database administrator: %w", err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	if err = checkBuilderRole(ctx, admin, cfg.BuilderRole); err != nil {
		return nil, err
	}
	var token [16]byte
	if _, err = rand.Read(token[:]); err != nil {
		return nil, fmt.Errorf("generate scratch identity: %w", err)
	}
	name := "lawreview_" + hex.EncodeToString(token[:])
	marker := "lawreview:" + hex.EncodeToString(token[:])
	oid, err := createScratch(ctx, admin, cfg.Template, name, marker)
	if err != nil {
		return nil, err
	}
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var actual *string
		var owned bool
		cleanupErr := admin.QueryRow(cleanCtx, `SELECT shobj_description(oid,'pg_database'),datdba=(SELECT oid FROM pg_catalog.pg_roles WHERE rolname=current_user) FROM pg_catalog.pg_database WHERE datname=$1`, name).Scan(&actual, &owned)
		if cleanupErr == nil && (!owned || actual == nil || *actual != marker) {
			cleanupErr = fmt.Errorf("scratch database ownership mismatch")
		}
		if cleanupErr == nil {
			cleanupErr = dropScratchByOID(cleanCtx, admin, name, oid)
		}
		if cleanupErr != nil {
			result = errors.Join(result, fmt.Errorf("clean scratch database %s: %w", name, cleanupErr))
			documents = nil
		}
	}()
	connection.Database = name
	conn, err := pgx.ConnectConfig(ctx, connection)
	if err != nil {
		return nil, fmt.Errorf("connect scratch database: %w", err)
	}
	checkErr := checkTemplate(ctx, conn, release.Extensions)
	closeErr := conn.Close(context.Background())
	if checkErr != nil {
		return nil, checkErr
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close template check connection: %w", closeErr)
	}
	var toc string
	if err = restoreDump(ctx, cfg, connection, endpoint.originalHost, name, path, release.DumpSHA256, release.DumpSize, release.Extensions, &toc); err != nil {
		return nil, err
	}
	conn, err = pgx.ConnectConfig(ctx, connection)
	if err != nil {
		return nil, fmt.Errorf("connect scratch database: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	documents, err = snapshot(ctx, conn, release, links, toc)
	if err != nil {
		return nil, fmt.Errorf("freeze law snapshot: %w", err)
	}
	return documents, nil
}

func restoreDump(ctx context.Context, cfg Config, connection *pgx.ConnConfig, originalHost, name, path, digest string, size int64, extensions map[string]string, toc *string) error {
	u, err := url.Parse(cfg.BuilderURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return fmt.Errorf("builder URL must be PostgreSQL URL")
	}
	tmpDir := cfg.TempDir
	if tmpDir == "" {
		tmpDir, err = filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return fmt.Errorf("resolve temporary directory: %w", err)
		}
	}
	if err = validateTempDir(tmpDir); err != nil {
		return err
	}
	env := make([]string, 0, len(os.Environ())+7)
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "PG") && !strings.HasPrefix(item, "TMPDIR=") {
			env = append(env, item)
		}
	}
	env = append(env, "TMPDIR="+tmpDir, "PGHOST="+originalHost, "PGPORT="+strconv.Itoa(int(connection.Port)), "PGUSER="+connection.User, "PGPASSWORD="+connection.Password)
	if !filepath.IsAbs(connection.Host) {
		env = append(env, "PGHOSTADDR="+connection.Host)
	}
	if ssl := u.Query().Get("sslmode"); ssl != "" {
		env = append(env, "PGSSLMODE="+ssl)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.PgRestore, "-l", path)
	cmd.Env = env
	var list bytes.Buffer
	cmd.Stdout = &list
	if err = pgrestore.Verify(path, digest, size); err != nil {
		return fmt.Errorf("verify dump before listing: %w", err)
	}
	err = cmd.Run()
	if verifyErr := pgrestore.Verify(path, digest, size); verifyErr != nil {
		return fmt.Errorf("verify dump after listing: %w", verifyErr)
	}
	if err != nil {
		return fmt.Errorf("list law dump: %w", err)
	}
	filtered, err := pgrestore.FilterLaw(list.String(), extensions)
	if err != nil {
		return fmt.Errorf("filter law dump: %w", err)
	}
	cmd = exec.CommandContext(ctx, cfg.PgRestore, "--no-owner", "--no-privileges", "--exit-on-error", "--use-list", "/dev/stdin", "--dbname", name, path)
	cmd.Env, cmd.Stdin = env, strings.NewReader(filtered)
	if err = pgrestore.Verify(path, digest, size); err != nil {
		return fmt.Errorf("verify dump before restore: %w", err)
	}
	err = cmd.Run()
	if verifyErr := pgrestore.Verify(path, digest, size); verifyErr != nil {
		return fmt.Errorf("verify dump after restore: %w", verifyErr)
	}
	if err != nil {
		return fmt.Errorf("restore law dump: %w", err)
	}
	if toc != nil {
		*toc = filtered
	}
	return nil
}
