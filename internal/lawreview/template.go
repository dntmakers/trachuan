package lawreview

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

type catalogQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func checkTemplate(ctx context.Context, conn *pgx.Conn, versions map[string]string) error {
	if err := checkExtensions(ctx, conn, versions); err != nil {
		return err
	}
	return checkTemplateCatalog(ctx, conn)
}

func checkExtensions(ctx context.Context, conn catalogQuerier, versions map[string]string) error {
	rows, err := conn.Query(ctx, `SELECT extname,extversion FROM pg_catalog.pg_extension`)
	if err != nil {
		return fmt.Errorf("read template extensions: %w", err)
	}
	found := map[string]string{}
	for rows.Next() {
		var name, version string
		if err = rows.Scan(&name, &version); err != nil {
			rows.Close()
			return fmt.Errorf("scan template extension: %w", err)
		}
		found[name] = version
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return fmt.Errorf("read template extensions: %w", err)
	}
	if len(found) != 3 || found["plpgsql"] == "" || found["vector"] != versions["vector"] || found["ltree"] != versions["ltree"] {
		return fmt.Errorf("template extension mismatch")
	}
	return nil
}

func validInitialPrivilege(oid uint32, kind string, member bool) bool {
	if oid < 16384 {
		return kind == "i"
	}
	return kind == "e" && member
}

func catalogSource(name string, readable bool) (string, string, error) {
	if readable {
		return name, "oid", nil
	}
	if name == "pg_user_mapping" {
		return "pg_user_mappings", "umid", nil
	}
	return "", "", fmt.Errorf("template catalog %s is unreadable", name)
}

func catalogSelects(ctx context.Context, conn catalogQuerier) ([]string, error) {
	rows, err := conn.Query(ctx, `SELECT c.oid,c.relname,has_table_privilege(current_user,c.oid,'SELECT') FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attname='oid' AND a.attnum>0 AND NOT a.attisdropped WHERE n.nspname='pg_catalog' AND c.relkind='r' AND NOT c.relisshared`)
	if err != nil {
		return nil, fmt.Errorf("enumerate template catalogs: %w", err)
	}
	var selects []string
	for rows.Next() {
		var oid uint32
		var name string
		var readable bool
		if err = rows.Scan(&oid, &name, &readable); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan template catalog: %w", err)
		}
		source, column, sourceErr := catalogSource(name, readable)
		if sourceErr != nil {
			rows.Close()
			return nil, sourceErr
		}
		selects = append(selects, fmt.Sprintf(`SELECT %d::oid AS classid,%s AS objid FROM %s WHERE %s>=16384`, oid, pgx.Identifier{column}.Sanitize(), pgx.Identifier{"pg_catalog", source}.Sanitize(), pgx.Identifier{column}.Sanitize()))
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, fmt.Errorf("enumerate template catalogs: %w", err)
	}
	if len(selects) == 0 {
		return nil, fmt.Errorf("template catalogs missing")
	}
	return selects, nil
}

func checkTemplateCatalog(ctx context.Context, conn *pgx.Conn) error {
	selects, err := catalogSelects(ctx, conn)
	if err != nil {
		return err
	}
	const owned = `WITH RECURSIVE owned(classid,objid) AS (
 SELECT 'pg_catalog.pg_extension'::regclass,e.oid FROM pg_catalog.pg_extension e WHERE e.extname IN ('vector','ltree')
 UNION SELECT d.classid,d.objid FROM pg_catalog.pg_depend d JOIN owned o ON d.refclassid=o.classid AND d.refobjid=o.objid WHERE d.deptype IN ('e','i','a')
) `
	query := owned + `, all_objects AS (` + strings.Join(selects, ` UNION ALL `) + `) SELECT EXISTS(SELECT 1 FROM all_objects a WHERE NOT EXISTS (SELECT 1 FROM owned o WHERE o.classid=a.classid AND o.objid=a.objid))`
	var dirty bool
	if err = conn.QueryRow(ctx, query).Scan(&dirty); err != nil {
		return fmt.Errorf("inspect template catalogs: %w", err)
	}
	if dirty {
		return fmt.Errorf("template contains unexpected catalog objects")
	}
	query = `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_foreign_server WHERE oid>=16384) OR EXISTS(SELECT 1 FROM pg_catalog.pg_foreign_data_wrapper WHERE oid>=16384), EXISTS(SELECT 1 FROM pg_catalog.pg_db_role_setting WHERE setdatabase=(SELECT oid FROM pg_catalog.pg_database WHERE datname=current_database())), EXISTS(SELECT 1 FROM pg_catalog.pg_default_acl)`
	var foreign, settings, defaultACL bool
	if err = conn.QueryRow(ctx, query).Scan(&foreign, &settings, &defaultACL); err != nil {
		return fmt.Errorf("inspect template privileges: %w", err)
	}
	if foreign || settings || defaultACL {
		return fmt.Errorf("template contains unexpected settings or privileges: foreign=%t settings=%t default_acl=%t", foreign, settings, defaultACL)
	}
	return checkInitialPrivileges(ctx, conn)
}

func checkInitialPrivileges(ctx context.Context, conn catalogQuerier) error {
	const query = `SELECT p.objoid,p.privtype::text, EXISTS(SELECT 1 FROM pg_catalog.pg_depend d JOIN pg_catalog.pg_extension e ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=e.oid WHERE d.classid=p.classoid AND d.objid=p.objoid AND d.deptype='e' AND e.extname IN ('vector','ltree')) FROM pg_catalog.pg_init_privs p`
	rows, err := conn.Query(ctx, query)
	if err != nil {
		return fmt.Errorf("read template initial privileges: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var oid uint32
		var kind string
		var member bool
		if err = rows.Scan(&oid, &kind, &member); err != nil {
			return fmt.Errorf("scan template initial privilege: %w", err)
		}
		if !validInitialPrivilege(oid, kind, member) {
			return fmt.Errorf("template contains unexpected initial privilege for oid %d", oid)
		}
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("read template initial privileges: %w", err)
	}
	return nil
}
