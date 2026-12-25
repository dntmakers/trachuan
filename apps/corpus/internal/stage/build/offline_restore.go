package build

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"danny.vn/trachuan/internal/builderurl"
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
	adminCfg, err := builderurl.ConnConfig(cfg.BuilderURL)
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
	if err := conn.QueryRow(ctx, `SELECT system_identifier::pg_catalog.text FROM pg_catalog.pg_control_system()`).Scan(&id); err != nil {
		return "", fmt.Errorf("read database cluster identity: %w", err)
	}
	return id, nil
}

func inspectDatabase(ctx context.Context, conn *pgx.Conn, name string) (exists, owned bool, marker string, err error) {
	var owner uint32
	var role *uint32
	var comment *string
	err = conn.QueryRow(ctx, `SELECT d.datdba, (SELECT r.oid FROM pg_catalog.pg_roles r WHERE r.rolname OPERATOR(pg_catalog.=) CURRENT_USER), pg_catalog.shobj_description(d.oid, 'pg_database') FROM pg_catalog.pg_database d WHERE d.datname OPERATOR(pg_catalog.=) $1`, name).Scan(&owner, &role, &comment)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, "", nil
	}
	if err != nil {
		return false, false, "", fmt.Errorf("inspect temporary database: %w", err)
	}
	if comment != nil {
		marker = *comment
	}
	return true, role != nil && *role == owner, marker, nil
}

func lockDatabaseName(ctx context.Context, admin *pgx.Conn, name string) error {
	if _, err := admin.Exec(ctx, `SELECT pg_catalog.pg_advisory_lock($1)`, advisoryKey(name)); err != nil {
		return fmt.Errorf("lock offline database: %w", err)
	}
	return nil
}

func commentDatabase(ctx context.Context, admin *pgx.Conn, name, marker string) error {
	var quoted string
	if err := admin.QueryRow(ctx, `SELECT pg_catalog.quote_literal($1::pg_catalog.text)`, marker).Scan(&quoted); err != nil {
		return fmt.Errorf("quote marker: %w", err)
	}
	if _, err := admin.Exec(ctx, `COMMENT ON DATABASE `+pgx.Identifier{name}.Sanitize()+` IS `+quoted); err != nil {
		return fmt.Errorf("mark temporary database: %w", err)
	}
	return nil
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

func VerifyTemporaryConnection(ctx context.Context, conn *pgx.Conn, name, marker, cluster string) error {
	if conn == nil || !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(name) || marker == "" || cluster == "" {
		return fmt.Errorf("invalid proof database identity")
	}
	if err := checkCluster(ctx, conn, cluster); err != nil {
		return err
	}
	var current string
	if err := conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&current); err != nil {
		return fmt.Errorf("inspect connected database: %w", err)
	}
	if current != name {
		return fmt.Errorf("temporary database name mismatch")
	}
	exists, owned, actual, err := inspectDatabase(ctx, conn, name)
	if err != nil {
		return err
	}
	if !exists || !owned || actual != marker {
		return fmt.Errorf("temporary database ownership mismatch")
	}
	return nil
}

func VerifyTemporaryDatabase(ctx context.Context, cfg Config, name, marker, cluster string) error {
	if !regexp.MustCompile(`^frameworks_proof_[0-9a-f]{32}_[0-9]+$`).MatchString(name) || marker == "" || cluster == "" {
		return fmt.Errorf("invalid proof database identity")
	}
	connCfg, err := builderurl.ConnConfig(cfg.BuilderURL)
	if err != nil {
		return fmt.Errorf("parse builder connection: %w", err)
	}
	connCfg.Database = name
	conn, err := pgx.ConnectConfig(ctx, connCfg)
	if err != nil {
		return fmt.Errorf("connect proof database: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	return VerifyTemporaryConnection(ctx, conn, name, marker, cluster)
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
	adminCfg, err := builderurl.ConnConfig(cfg.BuilderURL)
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
		if err = lockDatabaseName(phase, admin, name); err != nil {
			return false, err
		}
		exists, _, _, inspectErr := inspectDatabase(phase, admin, name)
		if inspectErr != nil {
			return false, inspectErr
		}
		if exists {
			return false, fmt.Errorf("temporary database already exists")
		}
		if _, err = admin.Exec(phase, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()+` TEMPLATE `+pgx.Identifier{cfg.Template}.Sanitize()); err != nil {
			return false, fmt.Errorf("create temporary database: %w", err)
		}
		return true, nil
	}, func(phase context.Context) error {
		return commentDatabase(phase, admin, name, marker)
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
	if err = VerifyTemporaryConnection(workCtx, conn, name, marker, cluster); err != nil {
		return true, err
	}
	return true, use(workCtx, conn)
}

func DropTemporaryDatabase(ctx context.Context, cfg Config, name, marker string, cluster ...string) error {
	if len(cluster) > 1 || (strings.HasPrefix(name, "frameworks_proof_") && (len(cluster) != 1 || cluster[0] == "")) {
		return fmt.Errorf("invalid cluster identity")
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(name) || cfg.BuilderURL == "" || marker == "" {
		return fmt.Errorf("invalid temporary database identity")
	}
	adminCfg, err := builderurl.ConnConfig(cfg.BuilderURL)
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
	if err = lockDatabaseName(ctx, admin, name); err != nil {
		return err
	}
	return dropChecked(ctx, admin, name, func() (bool, error) { return ownedTarget(ctx, admin, name, marker, nil) })
}

func ownedTarget(ctx context.Context, admin *pgx.Conn, name, marker string, owns func(string) bool) (bool, error) {
	exists, owned, actual, err := inspectDatabase(ctx, admin, name)
	if err != nil {
		return false, err
	}
	if exists && (!owned || actual != marker || (owns != nil && !owns(actual))) {
		return false, fmt.Errorf("temporary database cleanup ownership mismatch")
	}
	return exists, nil
}

func dropOfflineOwned(ctx context.Context, admin *pgx.Conn, name, marker string, owns func(string) bool) error {
	return dropChecked(ctx, admin, name, func() (bool, error) {
		exists, err := ownedTarget(ctx, admin, name, marker, owns)
		if err == nil && !exists {
			err = fmt.Errorf("temporary database cleanup ownership mismatch")
		}
		return exists, err
	})
}

func dropChecked(ctx context.Context, admin *pgx.Conn, name string, check func() (bool, error)) error {
	exists, err := check()
	if err != nil || !exists {
		return err
	}
	if err = waitIdle(ctx, admin, name); err != nil {
		return err
	}
	if exists, err = check(); err != nil || !exists {
		return err
	}
	if err = pgdrop.DropOnly(ctx, admin, name); err != nil {
		return fmt.Errorf("drop owned offline database: %w", err)
	}
	return nil
}

func waitIdle(ctx context.Context, admin *pgx.Conn, name string) error {
	deadline := time.Now().Add(sessionGrace)
	for {
		var active bool
		if err := admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_stat_activity a WHERE a.datname OPERATOR(pg_catalog.=) $1 AND a.usesysid IS NOT NULL)`, name).Scan(&active); err != nil {
			return fmt.Errorf("inspect database sessions: %w", err)
		}
		if !active {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("temporary database has active sessions")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func filterFrameworksRestoreList(list string) (string, error) {
	functions := map[string]bool{}
	for _, name := range []string{"reject_version_mutation", "reject_lifecycle_reset", "check_version_insert", "check_evidence_insert", "check_versions_seal_transition", "check_evidence_dependencies"} {
		functions[name+"()"] = true
	}
	return filterRestoreListAllowing(list, functions)
}
