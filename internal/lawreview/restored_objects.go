package lawreview

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

type tocObject struct {
	Kind   string `json:"kind"`
	Schema string `json:"schema"`
	Name   string `json:"name"`
}

func tocObjects(toc string) ([]tocObject, error) {
	var out []tocObject
	for _, line := range strings.Split(toc, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || strings.HasPrefix(f[0], ";") {
			continue
		}
		switch f[3] {
		case "TABLE", "SEQUENCE":
			if f[4] == "DATA" || f[4] == "ATTACH" || f[4] == "OWNED" || f[4] == "SET" {
				continue
			}
			if len(f) != 7 {
				return nil, fmt.Errorf("unsupported or ambiguous table/sequence TOC entry")
			}
			out = append(out, tocObject{Kind: f[3], Schema: f[4], Name: f[5]})
		}
	}
	return out, nil
}

func checkRestoredObjects(ctx context.Context, tx pgx.Tx, toc string) error {
	objects, err := tocObjects(toc)
	if err != nil {
		return err
	}
	if objects == nil {
		objects = []tocObject{}
	}
	raw, err := json.Marshal(objects)
	if err != nil {
		return fmt.Errorf("encode TOC identities: %w", err)
	}
	const direct = `WITH listed AS (SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(kind text,schema text,name text)), accepted AS (
 SELECT c.oid FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace JOIN listed l ON l.kind='TABLE' AND l.schema=n.nspname AND l.name=c.relname WHERE c.relkind IN ('r','p')
) SELECT EXISTS(
 SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_' AND c.relkind IN ('r','p','S')
 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid='pg_catalog.pg_class'::regclass AND d.objid=c.oid AND d.deptype='e')
 AND NOT EXISTS (SELECT 1 FROM listed l WHERE l.schema=n.nspname AND l.name=c.relname AND ((l.kind='TABLE' AND c.relkind IN ('r','p')) OR (l.kind='SEQUENCE' AND c.relkind='S')))
) OR EXISTS(
 SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_' AND c.relkind IN ('i','I')
 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid='pg_catalog.pg_class'::regclass AND d.objid=c.oid AND d.deptype='e')
 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_index i JOIN accepted a ON a.oid=i.indrelid WHERE i.indexrelid=c.oid)
) OR EXISTS(
 SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.oid>=16384
 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid='pg_catalog.pg_constraint'::regclass AND d.objid=k.oid AND d.deptype='e')
 AND (k.contype NOT IN ('c','f','p','u','n') OR NOT EXISTS (SELECT 1 FROM accepted a WHERE a.oid=k.conrelid)))`
	var unexpected bool
	if err = tx.QueryRow(ctx, direct, string(raw)).Scan(&unexpected); err != nil {
		return fmt.Errorf("inspect restored relations: %w", err)
	}
	if unexpected {
		return fmt.Errorf("restored relation absent from TOC")
	}
	selects, err := catalogSelects(ctx, tx)
	if err != nil {
		return err
	}
	const base = `WITH RECURSIVE listed AS (SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(kind text,schema text,name text)), accepted AS (
 SELECT c.oid FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace JOIN listed l ON l.kind='TABLE' AND l.schema=n.nspname AND l.name=c.relname WHERE c.relkind IN ('r','p')
), roots(classid,objid) AS (
 SELECT 'pg_catalog.pg_extension'::regclass,e.oid FROM pg_catalog.pg_extension e WHERE e.extname IN ('vector','ltree')
 UNION SELECT 'pg_catalog.pg_class'::regclass,c.oid FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace JOIN listed l ON l.schema=n.nspname AND l.name=c.relname AND ((l.kind='TABLE' AND c.relkind IN ('r','p')) OR (l.kind='SEQUENCE' AND c.relkind='S'))
 UNION SELECT 'pg_catalog.pg_class'::regclass,i.indexrelid FROM pg_catalog.pg_index i JOIN accepted a ON a.oid=i.indrelid
 UNION SELECT 'pg_catalog.pg_constraint'::regclass,k.oid FROM pg_catalog.pg_constraint k JOIN accepted a ON a.oid=k.conrelid WHERE k.contype IN ('c','f','p','u','n')
), owned(classid,objid) AS (SELECT classid,objid FROM roots UNION SELECT d.classid,d.objid FROM pg_catalog.pg_depend d JOIN owned o ON d.refclassid=o.classid AND d.refobjid=o.objid WHERE d.deptype IN ('e','i','a')),
 all_objects AS (`
	query := base + strings.Join(selects, ` UNION ALL `) + `) SELECT EXISTS(SELECT 1 FROM all_objects a WHERE NOT EXISTS (SELECT 1 FROM owned o WHERE o.classid=a.classid AND o.objid=a.objid))`
	if err = tx.QueryRow(ctx, query, string(raw)).Scan(&unexpected); err != nil {
		return fmt.Errorf("inspect restored catalog objects: %w", err)
	}
	if unexpected {
		return fmt.Errorf("restored catalog contains object absent from TOC")
	}
	var foreign, settings, acl bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_foreign_server WHERE oid>=16384) OR EXISTS(SELECT 1 FROM pg_catalog.pg_foreign_data_wrapper WHERE oid>=16384), EXISTS(SELECT 1 FROM pg_catalog.pg_db_role_setting WHERE setdatabase=(SELECT oid FROM pg_catalog.pg_database WHERE datname=current_database())), EXISTS(SELECT 1 FROM pg_catalog.pg_default_acl)`).Scan(&foreign, &settings, &acl); err != nil {
		return fmt.Errorf("inspect restored settings: %w", err)
	}
	if foreign || settings || acl {
		return fmt.Errorf("restored catalog contains foreign objects or settings")
	}
	return checkInitialPrivileges(ctx, tx)
}
