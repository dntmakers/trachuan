BEGIN;
SET LOCAL search_path = pg_catalog;

DO $grant$
BEGIN
    IF current_database() <> 'auth' THEN
        RAISE EXCEPTION 'grant manifest requires auth database';
    END IF;
    IF EXISTS (
        SELECT FROM pg_catalog.pg_namespace n
        WHERE n.nspname NOT IN ('public', 'information_schema')
          AND left(n.nspname, 3) <> 'pg_'
    ) THEN
        RAISE EXCEPTION 'unexpected auth schema';
    END IF;
    IF EXISTS (
        SELECT FROM pg_catalog.pg_roles r
        WHERE r.oid = to_regrole('auth_runtime')
          AND (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_auth_members m
        WHERE m.member = to_regrole('auth_runtime')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_parameter_acl a,
                    LATERAL pg_catalog.aclexplode(a.paracl) acl
        WHERE acl.grantee IN (0, to_regrole('auth_runtime'))
    ) THEN
        RAISE EXCEPTION 'runtime role has unsafe privileges';
    END IF;
    IF EXISTS (
        SELECT FROM pg_catalog.pg_class c
        WHERE c.relowner = to_regrole('auth_runtime')
          AND c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_namespace n
        WHERE n.nspowner = to_regrole('auth_runtime')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_proc p
        WHERE p.proowner = to_regrole('auth_runtime')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_database d
        WHERE d.datname = current_database() AND d.datdba = to_regrole('auth_runtime')
    ) THEN
        RAISE EXCEPTION 'runtime role owns database objects';
    END IF;
    EXECUTE format('REVOKE ALL PRIVILEGES ON DATABASE %I FROM PUBLIC, auth_runtime', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO auth_runtime', current_database());
END
$grant$;

REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE ALL PRIVILEGES ON SCHEMA public FROM auth_runtime;
GRANT USAGE ON SCHEMA public TO auth_runtime;
REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM PUBLIC, auth_runtime;
REVOKE ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public FROM PUBLIC, auth_runtime;
REVOKE ALL PRIVILEGES ON ALL ROUTINES IN SCHEMA public FROM PUBLIC, auth_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner REVOKE ALL ON TABLES FROM PUBLIC, auth_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner REVOKE ALL ON SEQUENCES FROM PUBLIC, auth_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner REVOKE ALL ON ROUTINES FROM PUBLIC, auth_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner IN SCHEMA public REVOKE ALL ON TABLES FROM PUBLIC, auth_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner IN SCHEMA public REVOKE ALL ON SEQUENCES FROM PUBLIC, auth_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE auth_owner IN SCHEMA public REVOKE ALL ON ROUTINES FROM PUBLIC, auth_runtime;

CREATE TEMP VIEW auth_acl_columns AS
SELECT n.nspname, c.oid AS relid, c.relname, c.relkind, a.attname, a.attnum, a.attacl
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S')
  AND a.attnum <> 0 AND NOT a.attisdropped;

DO $columns$
DECLARE
    col record;
BEGIN
    FOR col IN SELECT * FROM pg_temp.auth_acl_columns
    LOOP
        EXECUTE format('REVOKE ALL (%I) ON TABLE %I.%I FROM PUBLIC, auth_runtime', col.attname, col.nspname, col.relname);
    END LOOP;
END
$columns$;

GRANT SELECT ON public.corpus_release, public.frameworks_release TO auth_runtime;
GRANT SELECT (email, scope, revoked_at) ON public.framework_entitlement TO auth_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.account, public.personal_token, public.web_session,
    public.login_transaction, public.oauth_client, public.oauth_request, public.oauth_grant,
    public.oauth_code, public.oauth_token, public.email_link,
    public.pending_auth, public.totp_credential, public.totp_enrollment, public.recovery_code,
    public.mail_outbox, public.mail_delivery, public.issue_report TO auth_runtime;
GRANT SELECT, INSERT, UPDATE ON public.password_credential TO auth_runtime;
GRANT SELECT, INSERT, DELETE ON public.recovery_attempt, public.account_security_change TO auth_runtime;
GRANT SELECT, DELETE ON public.issue_report_export TO auth_runtime;
GRANT USAGE ON SEQUENCE public.mail_outbox_id_seq, public.email_link_id_seq TO auth_runtime;

DO $guard$
BEGIN
    IF EXISTS (
        WITH allowed(relname, privileges) AS (VALUES
            ('corpus_release', ARRAY['SELECT']), ('frameworks_release', ARRAY['SELECT']),
            ('account', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('personal_token', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('web_session', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('login_transaction', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('oauth_client', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('oauth_request', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('oauth_grant', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('oauth_code', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('oauth_token', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('email_link', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('pending_auth', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('totp_credential', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('totp_enrollment', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('recovery_code', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('mail_outbox', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('mail_delivery', ARRAY['SELECT','INSERT','UPDATE','DELETE']),
            ('issue_report', ARRAY['SELECT','INSERT','UPDATE','DELETE']), ('password_credential', ARRAY['SELECT','INSERT','UPDATE']),
            ('recovery_attempt', ARRAY['SELECT','INSERT','DELETE']), ('account_security_change', ARRAY['SELECT','INSERT','DELETE']),
            ('issue_report_export', ARRAY['SELECT','DELETE'])
        )
        SELECT FROM pg_catalog.pg_class c
        JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
        LEFT JOIN allowed a ON a.relname = c.relname
        CROSS JOIN unnest(ARRAY['SELECT','INSERT','UPDATE','DELETE','TRUNCATE','REFERENCES','TRIGGER','MAINTAIN']) p(privilege)
        WHERE n.nspname = 'public' AND c.relkind IN ('r','p','v','m','f')
          AND has_table_privilege(to_regrole('auth_runtime'), c.oid, p.privilege)
              IS DISTINCT FROM coalesce(p.privilege = ANY(a.privileges), false)
    ) OR EXISTS (
        SELECT FROM pg_temp.auth_acl_columns a
        CROSS JOIN unnest(ARRAY['SELECT','INSERT','UPDATE','REFERENCES']) p(privilege)
        WHERE has_column_privilege(to_regrole('auth_runtime'), a.relid, a.attnum, p.privilege)
          AND NOT CASE WHEN a.relkind = 'S' THEN
              CASE WHEN p.privilege IN ('SELECT','UPDATE') THEN
                  has_sequence_privilege(to_regrole('auth_runtime'), a.relid, p.privilege)
              ELSE false END
          ELSE has_table_privilege(to_regrole('auth_runtime'), a.relid, p.privilege) END
          AND NOT (a.relname = 'framework_entitlement' AND a.attname IN ('email','scope','revoked_at') AND p.privilege = 'SELECT')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_class c
        JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
        CROSS JOIN unnest(ARRAY['USAGE','SELECT','UPDATE']) p(privilege)
        WHERE n.nspname = 'public' AND c.relkind = 'S'
          AND has_sequence_privilege(to_regrole('auth_runtime'), c.oid, p.privilege)
              IS DISTINCT FROM (c.relname IN ('mail_outbox_id_seq','email_link_id_seq') AND p.privilege = 'USAGE')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_class c
        JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
        CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) acl
        WHERE n.nspname = 'public' AND c.relkind IN ('r','p','v','m','f','S')
          AND (acl.grantee = 0 OR (acl.grantee = to_regrole('auth_runtime') AND acl.is_grantable))
    ) OR EXISTS (
        SELECT FROM pg_temp.auth_acl_columns a
        CROSS JOIN LATERAL pg_catalog.aclexplode(a.attacl) acl
        WHERE acl.grantee = 0 OR (acl.grantee = to_regrole('auth_runtime') AND acl.is_grantable)
    ) OR has_database_privilege(to_regrole('auth_runtime'), current_database(), 'CREATE')
       OR has_database_privilege(to_regrole('auth_runtime'), current_database(), 'TEMP')
       OR EXISTS (
           SELECT FROM pg_catalog.pg_namespace n
           WHERE has_schema_privilege(to_regrole('auth_runtime'), n.oid, 'CREATE')
       ) OR EXISTS (
           SELECT FROM pg_catalog.pg_proc p
           JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
           WHERE n.nspname NOT IN ('pg_catalog', 'information_schema')
             AND left(n.nspname, 3) <> 'pg_'
             AND has_schema_privilege(to_regrole('auth_runtime'), n.oid, 'USAGE')
             AND has_function_privilege(to_regrole('auth_runtime'), p.oid, 'EXECUTE')
       ) THEN
        RAISE EXCEPTION 'runtime role has unsafe object privileges';
    END IF;
END
$guard$;

DROP VIEW pg_temp.auth_acl_columns;
COMMIT;
