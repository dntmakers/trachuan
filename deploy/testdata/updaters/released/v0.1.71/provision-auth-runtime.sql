\set ON_ERROR_STOP on
\getenv runtime_password RUNTIME_DB_PASSWORD
BEGIN;
DO $check$
DECLARE
  runtime oid := (SELECT oid FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_runtime');
BEGIN
  IF runtime IS NOT NULL AND (
       EXISTS (SELECT FROM pg_catalog.pg_shdepend WHERE refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_authid'::pg_catalog.regclass
               AND refobjid OPERATOR(pg_catalog.=) runtime AND deptype OPERATOR(pg_catalog.=) 'o')
    OR EXISTS (SELECT FROM pg_catalog.pg_auth_members WHERE member OPERATOR(pg_catalog.=) runtime OR roleid OPERATOR(pg_catalog.=) runtime)
    OR EXISTS (SELECT FROM pg_catalog.pg_parameter_acl p, pg_catalog.aclexplode(p.paracl) a WHERE a.grantee OPERATOR(pg_catalog.=) runtime)) THEN
    RAISE EXCEPTION 'unexpected runtime role ownership, membership or parameter grants';
  END IF;
END
$check$;
SELECT pg_catalog.format('CREATE ROLE auth_runtime NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L', :'runtime_password')
WHERE NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_runtime') \gexec
SELECT 'ALTER ROLE auth_runtime NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS'
FROM pg_catalog.pg_roles
WHERE rolname OPERATOR(pg_catalog.=) 'auth_runtime'
  AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls) \gexec
SELECT 'ALTER ROLE auth_runtime RESET ALL'
WHERE EXISTS (SELECT FROM pg_catalog.pg_db_role_setting
              WHERE setrole OPERATOR(pg_catalog.=) 'auth_runtime'::pg_catalog.regrole AND setdatabase OPERATOR(pg_catalog.=) 0) \gexec
SELECT pg_catalog.format('ALTER ROLE auth_runtime IN DATABASE %I RESET ALL', d.datname)
FROM pg_catalog.pg_db_role_setting s
JOIN pg_catalog.pg_database d ON d.oid OPERATOR(pg_catalog.=) s.setdatabase
WHERE s.setrole OPERATOR(pg_catalog.=) 'auth_runtime'::pg_catalog.regrole \gexec
COMMIT;
