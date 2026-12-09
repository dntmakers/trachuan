#!/usr/bin/env bash
set -euo pipefail
/usr/local/bin/postgres-admin.sh /usr/local/bin/wait-postgres.sh /var/run/postgresql
export AUTH_DB_PASSWORD CORPUS_READER_PASSWORD
AUTH_DB_PASSWORD=$(cat /run/secrets/auth_db_password)
CORPUS_READER_PASSWORD=$(cat /run/secrets/corpus_reader_password)
PGOPTIONS='-c log_statement=none -c log_min_error_statement=panic -c search_path=pg_catalog' \
/usr/local/bin/postgres-admin.sh psql -X -q --set ON_ERROR_STOP=1 --username postgres --dbname postgres <<'SQL'
\getenv auth_password AUTH_DB_PASSWORD
\getenv corpus_password CORPUS_READER_PASSWORD
SELECT 'CREATE ROLE auth_owner LOGIN' WHERE NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = 'auth_owner') \gexec
SELECT 'CREATE ROLE corpus_reader LOGIN' WHERE NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = 'corpus_reader') \gexec
SELECT pg_catalog.format('ALTER ROLE auth_owner PASSWORD %L', :'auth_password') \gexec
SELECT pg_catalog.format('ALTER ROLE corpus_reader PASSWORD %L', :'corpus_password') \gexec
ALTER ROLE auth_owner NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
ALTER ROLE corpus_reader NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
ALTER ROLE corpus_reader SET default_transaction_read_only = on;
SELECT 'CREATE DATABASE auth OWNER auth_owner' WHERE NOT EXISTS (SELECT FROM pg_catalog.pg_database WHERE datname = 'auth') \gexec
REVOKE ALL ON DATABASE auth FROM PUBLIC;
GRANT CONNECT ON DATABASE auth TO auth_owner;
\connect auth
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
SQL
unset AUTH_DB_PASSWORD CORPUS_READER_PASSWORD
pgdata=${PGDATA:?PGDATA must name the PostgreSQL data directory}
[[ -f $pgdata/pg_hba.conf && ! -L $pgdata/pg_hba.conf ]]
staged=$(mktemp "$pgdata/.pg_hba.XXXXXX")
trap 'rm -f "$staged"' EXIT
cat >"$staged" <<'HBA'
local auth auth_admin_portal scram-sha-256
host auth auth_admin_portal 127.0.0.1/32 scram-sha-256
host auth auth_admin_portal ::1/128 scram-sha-256
local all auth_admin_portal reject
host all auth_admin_portal all reject
local all all scram-sha-256
host all all 127.0.0.1/32 scram-sha-256
host all all ::1/128 scram-sha-256
HBA
chmod 0600 "$staged"
mv -f "$staged" "$pgdata/pg_hba.conf"
