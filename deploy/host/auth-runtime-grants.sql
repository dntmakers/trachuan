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

DO $columns$
DECLARE
    col record;
BEGIN
    FOR col IN
        SELECT n.nspname, c.relname, a.attname
        FROM pg_catalog.pg_class c
        JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
        JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
        WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
          AND a.attnum > 0 AND NOT a.attisdropped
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
    IF has_database_privilege(to_regrole('auth_runtime'), current_database(), 'CREATE')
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

COMMIT;
