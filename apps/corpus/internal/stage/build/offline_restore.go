package build

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"danny.vn/trachuan/internal/pgdrop"
	"github.com/jackc/pgx/v5"
)

func RestoreDatabase(ctx context.Context, cfg Config, name, path string) error {
	if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(name) || cfg.PgRestore == "" || path == "" {
		return fmt.Errorf("invalid restore configuration")
	}
	return pgRestoreFiltered(ctx, cfg, name, path, filterFrameworksRestoreList)
}

func WithTemporaryDatabase(ctx context.Context, cfg Config, name, marker string, owns func(string) bool, use func(context.Context, *pgx.Conn) error) error {
	return withOfflineDatabase(ctx, cfg, name, marker, owns, true, use)
}

func DatabaseClusterID(ctx context.Context, cfg Config) (string, error) {
	adminCfg, err := pgx.ParseConfig(cfg.BuilderURL)
	if err != nil {
		return "", fmt.Errorf("parse builder connection: %w", err)
	}
	adminCfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, adminCfg)
	if err != nil {
		return "", fmt.Errorf("connect builder administrator: %w", err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	return clusterID(ctx, admin)
}

func clusterID(ctx context.Context, conn *pgx.Conn) (string, error) {
	var id string
	if err := conn.QueryRow(ctx, `SELECT system_identifier::text FROM pg_catalog.pg_control_system()`).Scan(&id); err != nil {
		return "", fmt.Errorf("read database cluster identity: %w", err)
	}
	return id, nil
}

func checkCluster(ctx context.Context, conn *pgx.Conn, expected string) error {
	id, err := clusterID(ctx, conn)
	if err != nil {
		return err
	}
	if expected == "" || id != expected {
		return fmt.Errorf("database cluster identity mismatch")
	}
	return nil
}

func createAndMark(ctx context.Context, create func(context.Context) (bool, error), mark func(context.Context) error) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	phase, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	created, err := create(phase)
	if err != nil {
		return created, err
	}
	return created, mark(phase)
}

func CreateTemporaryDatabase(ctx context.Context, cfg Config, name, marker, cluster string, use func(context.Context, *pgx.Conn) error) (created bool, result error) {
	if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(name) || cfg.BuilderURL == "" || cfg.Template == "" || marker == "" || use == nil {
		return false, fmt.Errorf("invalid temporary database configuration")
	}
	adminCfg, err := pgx.ParseConfig(cfg.BuilderURL)
	if err != nil {
		return false, fmt.Errorf("parse builder connection: %w", err)
	}
	adminCfg.Database = "postgres"
	var admin *pgx.Conn
	defer func() {
		if admin != nil {
			result = errors.Join(result, admin.Close(context.Background()))
		}
	}()
	created, err = createAndMark(ctx, func(phase context.Context) (bool, error) {
		admin, err = pgx.ConnectConfig(phase, adminCfg)
		if err != nil {
			return false, fmt.Errorf("connect builder administrator: %w", err)
		}
		if err = checkCluster(phase, admin, cluster); err != nil {
			return false, err
		}
		if _, err = admin.Exec(phase, `SELECT pg_advisory_lock($1)`, advisoryKey(name)); err != nil {
			return false, fmt.Errorf("lock offline database: %w", err)
		}
		var exists bool
		if err = admin.QueryRow(phase, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil {
			return false, fmt.Errorf("inspect temporary database: %w", err)
		}
		if exists {
			return false, fmt.Errorf("temporary database already exists")
		}
		if _, err = admin.Exec(phase, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()+` TEMPLATE `+pgx.Identifier{cfg.Template}.Sanitize()); err != nil {
			return false, fmt.Errorf("create temporary database: %w", err)
		}
		return true, nil
	}, func(phase context.Context) error {
		return writeMarker(phase, admin, name, marker)
	})
	if err != nil {
		return created, err
	}
	if err = ctx.Err(); err != nil {
		return true, err
	}
	workCtx, workCancel := context.WithCancel(ctx)
	defer workCancel()
	stop := watchLock(workCtx, admin, workCancel, nil)
	defer func() { result = watchError(result, stop()) }()
	dbCfg := adminCfg.Copy()
	dbCfg.Database = name
	conn, err := pgx.ConnectConfig(workCtx, dbCfg)
	if err != nil {
		return true, fmt.Errorf("connect temporary database: %w", err)
	}
	defer func() { result = errors.Join(result, conn.Close(context.Background())) }()
	return true, use(workCtx, conn)
}

func DropTemporaryDatabase(ctx context.Context, cfg Config, name, marker string, cluster ...string) error {
	if len(cluster) > 1 {
		return fmt.Errorf("invalid cluster identity")
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(name) || cfg.BuilderURL == "" || marker == "" {
		return fmt.Errorf("invalid temporary database identity")
	}
	adminCfg, err := pgx.ParseConfig(cfg.BuilderURL)
	if err != nil {
		return fmt.Errorf("parse builder connection: %w", err)
	}
	adminCfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, adminCfg)
	if err != nil {
		return fmt.Errorf("connect builder administrator: %w", err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	if len(cluster) == 1 {
		if err = checkCluster(ctx, admin, cluster[0]); err != nil {
			return err
		}
	}
	if _, err = admin.Exec(ctx, `SELECT pg_advisory_lock($1)`, advisoryKey(name)); err != nil {
		return fmt.Errorf("lock offline database: %w", err)
	}
	var exists bool
	if err = admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("inspect temporary database: %w", err)
	}
	if !exists {
		return nil
	}
	return dropOfflineOwned(ctx, admin, name, marker, func(actual string) bool { return actual == marker })
}

func dropOfflineOwned(ctx context.Context, admin *pgx.Conn, name, marker string, owns func(string) bool) error {
	actual, err := readMarker(ctx, admin, name)
	if err != nil {
		return err
	}
	var owned bool
	if err = admin.QueryRow(ctx, `SELECT datdba=(SELECT oid FROM pg_roles WHERE rolname=current_user) FROM pg_database WHERE datname=$1`, name).Scan(&owned); err != nil {
		return fmt.Errorf("inspect cleanup ownership: %w", err)
	}
	if !owned || actual != marker || !owns(actual) {
		return fmt.Errorf("temporary database cleanup ownership mismatch")
	}
	if err = waitSessions(ctx, admin, name, sessionGrace); err != nil {
		return err
	}
	if err = pgdrop.DropOnly(ctx, admin, name); err != nil {
		return fmt.Errorf("drop owned offline database: %w", err)
	}
	return nil
}

func filterFrameworksRestoreList(list string) (string, error) {
	functions := map[string]bool{}
	for _, name := range []string{"reject_version_mutation", "reject_lifecycle_reset", "check_version_insert", "check_evidence_insert", "check_versions_seal_transition", "check_evidence_dependencies"} {
		functions[name+"()"] = true
	}
	return filterRestoreListAllowing(list, functions)
}
