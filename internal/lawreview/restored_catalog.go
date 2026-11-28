package lawreview

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func checkRestoredCatalog(ctx context.Context, tx pgx.Tx, versions map[string]string, toc string) error {
	if err := checkExtensions(ctx, tx, versions); err != nil {
		return err
	}
	var unsafe bool
	const policy = `SELECT
 EXISTS(SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE c.relkind IN ('v','m') AND n.nspname <> 'information_schema' AND left(n.nspname,3)<>'pg_') OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_trigger WHERE NOT tgisinternal) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname <> 'information_schema' AND left(n.nspname,3)<>'pg_' AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid='pg_catalog.pg_proc'::regclass AND d.objid=p.oid AND d.deptype='e')) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_rewrite r JOIN pg_catalog.pg_class c ON c.oid=r.ev_class JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE r.rulename<>'_RETURN' AND n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_') OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE relkind IN ('r','p') AND (relrowsecurity OR relforcerowsecurity)) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_policy) OR EXISTS(SELECT 1 FROM pg_catalog.pg_event_trigger) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_operator o JOIN pg_catalog.pg_namespace n ON n.oid=o.oprnamespace WHERE n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_' AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid='pg_catalog.pg_operator'::regclass AND d.objid=o.oid AND d.deptype='e')) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_cast c WHERE c.oid>=16384 AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid='pg_catalog.pg_cast'::regclass AND d.objid=c.oid AND d.deptype='e')) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_namespace n WHERE n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_' AND n.nspname<>'public') OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_' AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_depend d WHERE d.classid='pg_catalog.pg_type'::regclass AND d.objid=t.oid AND d.deptype='e') AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_class c WHERE c.oid=t.typrelid AND c.relkind<>'c') AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_type a WHERE a.typarray=t.oid)) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_db_role_setting s JOIN pg_catalog.pg_database d ON d.oid=s.setdatabase WHERE d.datname=current_database()) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_database d CROSS JOIN LATERAL aclexplode(coalesce(d.datacl,acldefault('d',d.datdba))) x WHERE d.datname=current_database() AND x.grantee<>d.datdba) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace CROSS JOIN LATERAL aclexplode(c.relacl) x WHERE x.grantee<>c.relowner AND n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_') OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid=a.attrelid JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace CROSS JOIN LATERAL aclexplode(a.attacl) x WHERE x.grantee<>c.relowner AND n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_') OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_namespace n CROSS JOIN LATERAL aclexplode(n.nspacl) x WHERE n.nspname<>'information_schema' AND left(n.nspname,3)<>'pg_' AND x.grantee<>n.nspowner AND NOT (x.grantee=0 AND x.privilege_type='USAGE' AND NOT x.is_grantable)) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_default_acl) OR
 EXISTS(SELECT 1 FROM pg_catalog.pg_extension e JOIN pg_catalog.pg_roles r ON r.oid=e.extowner JOIN pg_catalog.pg_namespace n ON n.oid=e.extnamespace WHERE e.extname IN ('vector','ltree') AND (NOT r.rolsuper OR n.nspname<>'public'))`
	if err := tx.QueryRow(ctx, policy).Scan(&unsafe); err != nil {
		return fmt.Errorf("read restored catalog policy: %w", err)
	}
	if unsafe {
		return fmt.Errorf("restored catalog contains forbidden objects or access")
	}
	return checkRestoredObjects(ctx, tx, toc)
}
