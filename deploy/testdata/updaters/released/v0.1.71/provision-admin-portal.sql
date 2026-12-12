\set ON_ERROR_STOP on
\getenv portal_password ADMIN_PORTAL_DB_PASSWORD
BEGIN;
CREATE TEMP TABLE portal_policy_before AS
SELECT 'database' AS kind, oid::pg_catalog.text AS object, datacl::pg_catalog.text AS acl FROM pg_catalog.pg_database
UNION ALL SELECT 'schema', oid::pg_catalog.text, nspacl::pg_catalog.text FROM pg_catalog.pg_namespace
UNION ALL SELECT 'relation', oid::pg_catalog.text, relacl::pg_catalog.text FROM pg_catalog.pg_class WHERE relacl IS NOT NULL
UNION ALL SELECT 'column', attrelid::pg_catalog.text || ':' || attnum::pg_catalog.text, attacl::pg_catalog.text FROM pg_catalog.pg_attribute WHERE attnum > 0 AND NOT attisdropped AND attacl IS NOT NULL
UNION ALL SELECT 'routine', oid::pg_catalog.text, proacl::pg_catalog.text FROM pg_catalog.pg_proc
UNION ALL SELECT 'default', oid::pg_catalog.text, defaclacl::pg_catalog.text FROM pg_catalog.pg_default_acl;
DO $check$
DECLARE
  portal oid := (SELECT oid FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_admin_portal');
  owner oid := (SELECT oid FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_owner');
BEGIN
  IF pg_catalog.current_database() OPERATOR(pg_catalog.<>) 'auth' OR owner IS NULL THEN
    RAISE EXCEPTION 'portal provisioning needs the auth database and auth_owner';
  END IF;
  IF (SELECT datdba FROM pg_catalog.pg_database WHERE datname OPERATOR(pg_catalog.=) 'auth') OPERATOR(pg_catalog.<>) owner
     OR (SELECT relowner FROM pg_catalog.pg_class WHERE oid OPERATOR(pg_catalog.=) pg_catalog.to_regclass('public.framework_entitlement')) IS DISTINCT FROM owner
     OR (SELECT relowner FROM pg_catalog.pg_class WHERE oid OPERATOR(pg_catalog.=) pg_catalog.to_regclass('public.framework_entitlement_event')) IS DISTINCT FROM owner
     OR NOT EXISTS (SELECT FROM pg_catalog.pg_proc WHERE oid OPERATOR(pg_catalog.=) pg_catalog.to_regprocedure('public.account_email(text)')
                    AND proowner OPERATOR(pg_catalog.=) owner AND NOT prosecdef AND provolatile OPERATOR(pg_catalog.=) 'i') THEN
    RAISE EXCEPTION 'unexpected portal catalog ownership';
  END IF;
  IF portal IS NOT NULL AND (
       EXISTS (SELECT FROM pg_catalog.pg_class WHERE relowner OPERATOR(pg_catalog.=) portal)
    OR EXISTS (SELECT FROM pg_catalog.pg_proc WHERE proowner OPERATOR(pg_catalog.=) portal)
    OR EXISTS (SELECT FROM pg_catalog.pg_namespace WHERE nspowner OPERATOR(pg_catalog.=) portal)
    OR EXISTS (SELECT FROM pg_catalog.pg_type WHERE typowner OPERATOR(pg_catalog.=) portal)
    OR EXISTS (SELECT FROM pg_catalog.pg_database WHERE datdba OPERATOR(pg_catalog.=) portal)
    OR EXISTS (SELECT FROM pg_catalog.pg_auth_members WHERE member OPERATOR(pg_catalog.=) portal OR roleid OPERATOR(pg_catalog.=) portal)
    OR EXISTS (SELECT FROM pg_catalog.pg_parameter_acl p, pg_catalog.aclexplode(p.paracl) a WHERE a.grantee OPERATOR(pg_catalog.=) portal)
    OR EXISTS (SELECT FROM pg_catalog.pg_database d, pg_catalog.aclexplode(d.datacl) a
               WHERE a.grantee OPERATOR(pg_catalog.=) portal
               AND (d.datname OPERATOR(pg_catalog.<>) 'auth' OR a.privilege_type OPERATOR(pg_catalog.<>) 'CONNECT'))) THEN
    RAISE EXCEPTION 'unexpected portal role ownership or grants';
  END IF;
END
$check$;
SELECT 'CREATE ROLE auth_admin_portal NOLOGIN'
WHERE NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_admin_portal') \gexec
\if :login_off
ALTER ROLE auth_admin_portal NOLOGIN;
\endif
SELECT pg_catalog.format('ALTER ROLE auth_admin_portal PASSWORD %L', :'portal_password') \gexec
ALTER ROLE auth_admin_portal NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
ALTER ROLE auth_admin_portal RESET ALL;
SELECT pg_catalog.format('ALTER ROLE auth_admin_portal IN DATABASE %I RESET ALL', d.datname)
FROM pg_catalog.pg_db_role_setting s
JOIN pg_catalog.pg_database d ON d.oid OPERATOR(pg_catalog.=) s.setdatabase
WHERE s.setrole OPERATOR(pg_catalog.=) 'auth_admin_portal'::pg_catalog.regrole \gexec
GRANT CONNECT ON DATABASE auth TO auth_owner;
SELECT 'GRANT CONNECT ON DATABASE auth TO activator'
WHERE EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'activator') \gexec
GRANT CONNECT ON DATABASE auth TO auth_admin_portal;
REVOKE ALL ON DATABASE auth FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
SELECT pg_catalog.format('REVOKE EXECUTE ON ROUTINE %s FROM PUBLIC', p.oid::pg_catalog.regprocedure)
FROM pg_catalog.pg_proc p
JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) p.pronamespace
WHERE n.nspname OPERATOR(pg_catalog.=) 'public' AND p.proowner OPERATOR(pg_catalog.=) 'auth_owner'::pg_catalog.regrole
AND p.prokind OPERATOR(pg_catalog.=) ANY (ARRAY['f', 'p']::"char"[]) \gexec
ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner REVOKE EXECUTE ON ROUTINES FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO auth_admin_portal;
GRANT EXECUTE ON FUNCTION public.account_email(text) TO auth_admin_portal;
GRANT SELECT (id, email, scope, granted_at, granted_by, revoked_at, revoked_by, revoke_reason),
      INSERT (email, scope, granted_by),
      UPDATE (revoked_at, revoked_by, revoke_reason)
ON public.framework_entitlement TO auth_admin_portal;
GRANT SELECT (id, entitlement_id, occurred_at, actor, action, email, scope, reason),
      INSERT (entitlement_id, occurred_at, actor, action, email, scope, reason)
ON public.framework_entitlement_event TO auth_admin_portal;
\if :check_policy
DO $hold$
BEGIN
  IF EXISTS (
    WITH current_policy AS (
      SELECT 'database' AS kind, oid::pg_catalog.text AS object, datacl::pg_catalog.text AS acl FROM pg_catalog.pg_database
      UNION ALL SELECT 'schema', oid::pg_catalog.text, nspacl::pg_catalog.text FROM pg_catalog.pg_namespace
      UNION ALL SELECT 'relation', oid::pg_catalog.text, relacl::pg_catalog.text FROM pg_catalog.pg_class WHERE relacl IS NOT NULL
      UNION ALL SELECT 'column', attrelid::pg_catalog.text || ':' || attnum::pg_catalog.text, attacl::pg_catalog.text FROM pg_catalog.pg_attribute WHERE attnum > 0 AND NOT attisdropped AND attacl IS NOT NULL
      UNION ALL SELECT 'routine', oid::pg_catalog.text, proacl::pg_catalog.text FROM pg_catalog.pg_proc
      UNION ALL SELECT 'default', oid::pg_catalog.text, defaclacl::pg_catalog.text FROM pg_catalog.pg_default_acl
    )
    (SELECT * FROM pg_temp.portal_policy_before EXCEPT SELECT * FROM current_policy)
    UNION ALL
    (SELECT * FROM current_policy EXCEPT SELECT * FROM pg_temp.portal_policy_before)
  ) THEN
    RAISE EXCEPTION 'portal operator hold required';
  END IF;
END
$hold$;
\endif
DO $verify$
DECLARE
  portal oid := 'auth_admin_portal'::pg_catalog.regrole;
  entitlement oid := 'public.framework_entitlement'::pg_catalog.regclass;
  event oid := 'public.framework_entitlement_event'::pg_catalog.regclass;
  email oid := 'public.account_email(text)'::pg_catalog.regprocedure;
BEGIN
  IF EXISTS (SELECT FROM pg_catalog.pg_roles WHERE oid OPERATOR(pg_catalog.=) portal
             AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) THEN
    RAISE EXCEPTION 'unexpected portal role attributes';
  END IF;
  IF pg_catalog.has_database_privilege(portal, 'auth', 'TEMP') OR pg_catalog.has_database_privilege(portal, 'auth', 'CREATE')
     OR pg_catalog.has_schema_privilege(portal, 'public', 'CREATE') OR NOT pg_catalog.has_schema_privilege(portal, 'public', 'USAGE') THEN
    RAISE EXCEPTION 'unexpected portal database or schema privileges';
  END IF;
  IF EXISTS (SELECT FROM pg_catalog.pg_namespace n
             WHERE n.nspname OPERATOR(pg_catalog.!~) '^pg_' AND n.nspname OPERATOR(pg_catalog.<>) 'information_schema'
             AND (pg_catalog.has_schema_privilege(portal, n.oid, 'CREATE')
                  OR (n.nspname OPERATOR(pg_catalog.<>) 'public' AND pg_catalog.has_schema_privilege(portal, n.oid, 'USAGE')))) THEN
    RAISE EXCEPTION 'excessive portal schema privileges';
  END IF;
  IF EXISTS (
    WITH catalog_acls AS (
      SELECT 'pg_class'::pg_catalog.regclass AS classid, c.oid AS objectid, 0 AS subid,
             COALESCE(c.relacl, pg_catalog.acldefault(CASE WHEN c.relkind OPERATOR(pg_catalog.=) 'S' THEN 'S'::"char" ELSE 'r'::"char" END, c.relowner)) AS acl,
             CASE WHEN n.nspname OPERATOR(pg_catalog.=) 'information_schema' AND c.relowner OPERATOR(pg_catalog.=) 'postgres'::pg_catalog.regrole
                  AND ((c.relkind OPERATOR(pg_catalog.=) 'r' AND c.relname::pg_catalog.text OPERATOR(pg_catalog.=) ANY (ARRAY['sql_features','sql_implementation_info','sql_sizing']))
                    OR (c.relkind OPERATOR(pg_catalog.=) 'v' AND c.relname::pg_catalog.text OPERATOR(pg_catalog.=) ANY (ARRAY[
                      'administrable_role_authorizations','applicable_roles','attributes','character_sets','check_constraint_routine_usage','check_constraints',
                      'collation_character_set_applicability','collations','column_column_usage','column_domain_usage','column_options','column_privileges',
                      'column_udt_usage','columns','constraint_column_usage','constraint_table_usage','data_type_privileges','domain_constraints','domain_udt_usage',
                      'domains','element_types','enabled_roles','foreign_data_wrapper_options','foreign_data_wrappers','foreign_server_options','foreign_servers',
                      'foreign_table_options','foreign_tables','information_schema_catalog_name','key_column_usage','parameters','referential_constraints',
                      'role_column_grants','role_routine_grants','role_table_grants','role_udt_grants','role_usage_grants','routine_column_usage',
                      'routine_privileges','routine_routine_usage','routine_sequence_usage','routine_table_usage','routines','schemata','sequences',
                      'table_constraints','table_privileges','tables','triggered_update_columns','triggers','udt_privileges','usage_privileges',
                      'user_defined_types','user_mapping_options','user_mappings','view_column_usage','view_routine_usage','view_table_usage','views'])))
                  THEN pg_catalog.acldefault('r', c.relowner) OPERATOR(pg_catalog.||) ARRAY[pg_catalog.makeaclitem(0::pg_catalog.oid, c.relowner, 'SELECT', false)]
                  ELSE pg_catalog.acldefault(CASE WHEN c.relkind OPERATOR(pg_catalog.=) 'S' THEN 'S'::"char" ELSE 'r'::"char" END, c.relowner) END AS fallback
      FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
      WHERE n.nspname OPERATOR(pg_catalog.~) '^pg_' OR n.nspname OPERATOR(pg_catalog.=) 'information_schema'
      UNION ALL
      SELECT 'pg_class'::pg_catalog.regclass, c.oid, a.attnum::pg_catalog.int4, a.attacl, NULL::pg_catalog.aclitem[]
      FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid OPERATOR(pg_catalog.=) a.attrelid
      JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
      WHERE a.attnum OPERATOR(pg_catalog.>) 0 AND NOT a.attisdropped AND (n.nspname OPERATOR(pg_catalog.~) '^pg_' OR n.nspname OPERATOR(pg_catalog.=) 'information_schema')
      UNION ALL
      SELECT 'pg_proc'::pg_catalog.regclass, p.oid, 0, COALESCE(p.proacl, pg_catalog.acldefault('f', p.proowner)), pg_catalog.acldefault('f', p.proowner)
      FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) p.pronamespace
      WHERE n.nspname OPERATOR(pg_catalog.~) '^pg_' OR n.nspname OPERATOR(pg_catalog.=) 'information_schema'
      UNION ALL
      SELECT 'pg_namespace'::pg_catalog.regclass, n.oid, 0, COALESCE(n.nspacl, pg_catalog.acldefault('n', n.nspowner)),
             CASE WHEN n.nspname OPERATOR(pg_catalog.=) 'information_schema' AND n.nspowner OPERATOR(pg_catalog.=) 'postgres'::pg_catalog.regrole
                  THEN pg_catalog.acldefault('n', n.nspowner) OPERATOR(pg_catalog.||) ARRAY[pg_catalog.makeaclitem(0::pg_catalog.oid, n.nspowner, 'USAGE', false)]
                  ELSE pg_catalog.acldefault('n', n.nspowner) END
      FROM pg_catalog.pg_namespace n WHERE n.nspname OPERATOR(pg_catalog.~) '^pg_' OR n.nspname OPERATOR(pg_catalog.=) 'information_schema'
    )
    SELECT FROM catalog_acls c
    LEFT JOIN pg_catalog.pg_init_privs i ON i.classoid OPERATOR(pg_catalog.=) c.classid AND i.objoid OPERATOR(pg_catalog.=) c.objectid AND i.objsubid OPERATOR(pg_catalog.=) c.subid
    CROSS JOIN LATERAL pg_catalog.aclexplode(c.acl) a
    WHERE a.grantee OPERATOR(pg_catalog.=) ANY (ARRAY[0::pg_catalog.oid, portal])
      AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(COALESCE(i.initprivs, c.fallback)) b
                      WHERE b.grantee OPERATOR(pg_catalog.=) a.grantee AND b.grantor OPERATOR(pg_catalog.=) a.grantor
                      AND b.privilege_type OPERATOR(pg_catalog.=) a.privilege_type AND (b.is_grantable OR NOT a.is_grantable))
  ) THEN
    RAISE EXCEPTION 'unexpected portal system catalog privileges';
  END IF;
  IF EXISTS (
    SELECT FROM pg_catalog.pg_database d CROSS JOIN LATERAL pg_catalog.aclexplode(d.datacl) a WHERE a.grantee OPERATOR(pg_catalog.=) portal AND a.is_grantable
    UNION ALL SELECT FROM pg_catalog.pg_namespace n CROSS JOIN LATERAL pg_catalog.aclexplode(n.nspacl) a WHERE a.grantee OPERATOR(pg_catalog.=) portal AND a.is_grantable
    UNION ALL SELECT FROM pg_catalog.pg_class c CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a WHERE a.grantee OPERATOR(pg_catalog.=) portal AND a.is_grantable
    UNION ALL SELECT FROM pg_catalog.pg_attribute c CROSS JOIN LATERAL pg_catalog.aclexplode(c.attacl) a WHERE a.grantee OPERATOR(pg_catalog.=) portal AND a.is_grantable
    UNION ALL SELECT FROM pg_catalog.pg_proc p CROSS JOIN LATERAL pg_catalog.aclexplode(p.proacl) a WHERE a.grantee OPERATOR(pg_catalog.=) portal AND a.is_grantable
  ) THEN
    RAISE EXCEPTION 'unexpected portal grant option';
  END IF;
  IF EXISTS (SELECT FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
             WHERE n.nspname OPERATOR(pg_catalog.<>) ALL (ARRAY['pg_catalog', 'information_schema'])
             AND n.nspname OPERATOR(pg_catalog.!~) '^pg_toast'
             AND c.relkind OPERATOR(pg_catalog.=) ANY (ARRAY['r', 'p', 'v', 'm', 'f', 'S']::"char"[])
             AND (pg_catalog.has_table_privilege(portal, c.oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER, MAINTAIN')
                  OR (c.oid OPERATOR(pg_catalog.<>) ALL (ARRAY[entitlement, event])
                      AND pg_catalog.has_any_column_privilege(portal, c.oid, 'SELECT, INSERT, UPDATE, REFERENCES')))) THEN
    RAISE EXCEPTION 'excessive portal table or sequence privileges';
  END IF;
  IF EXISTS (SELECT FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
             WHERE n.nspname OPERATOR(pg_catalog.<>) ALL (ARRAY['pg_catalog', 'information_schema'])
             AND CASE WHEN c.relkind OPERATOR(pg_catalog.=) 'S'
                      THEN pg_catalog.has_sequence_privilege(portal, c.oid, 'USAGE, SELECT, UPDATE') ELSE false END) THEN
    RAISE EXCEPTION 'excessive portal sequence privileges';
  END IF;
  IF EXISTS (SELECT FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) p.pronamespace
             WHERE n.nspname OPERATOR(pg_catalog.!~) '^pg_' AND n.nspname OPERATOR(pg_catalog.<>) 'information_schema' AND p.oid OPERATOR(pg_catalog.<>) email
             AND pg_catalog.has_function_privilege(portal, p.oid, 'EXECUTE')) THEN
    RAISE EXCEPTION 'excessive portal routine privileges';
  END IF;
  IF EXISTS (SELECT FROM pg_catalog.pg_attribute a
             WHERE a.attrelid OPERATOR(pg_catalog.=) ANY (ARRAY[entitlement, event]) AND a.attnum OPERATOR(pg_catalog.>) 0 AND NOT a.attisdropped
             AND (pg_catalog.has_column_privilege(portal, a.attrelid, a.attnum, 'SELECT') OPERATOR(pg_catalog.=) (a.attname OPERATOR(pg_catalog.=) 'note')
                  OR pg_catalog.has_column_privilege(portal, a.attrelid, a.attnum, 'REFERENCES')
                  OR pg_catalog.has_column_privilege(portal, a.attrelid, a.attnum, 'INSERT') OPERATOR(pg_catalog.<>) (a.attname::pg_catalog.text OPERATOR(pg_catalog.=) ANY (
                       CASE WHEN a.attrelid OPERATOR(pg_catalog.=) entitlement THEN ARRAY['email', 'scope', 'granted_by']
                            ELSE ARRAY['entitlement_id', 'occurred_at', 'actor', 'action', 'email', 'scope', 'reason'] END))
                  OR pg_catalog.has_column_privilege(portal, a.attrelid, a.attnum, 'UPDATE') OPERATOR(pg_catalog.<>) (
                       a.attrelid OPERATOR(pg_catalog.=) entitlement
                       AND a.attname::pg_catalog.text OPERATOR(pg_catalog.=) ANY (ARRAY['revoked_at', 'revoked_by', 'revoke_reason'])))) THEN
    RAISE EXCEPTION 'portal column privileges differ from the contract';
  END IF;
  IF NOT pg_catalog.has_function_privilege(portal, email, 'EXECUTE') THEN
    RAISE EXCEPTION 'portal cannot evaluate email checks';
  END IF;
END
$verify$;
COMMIT;
