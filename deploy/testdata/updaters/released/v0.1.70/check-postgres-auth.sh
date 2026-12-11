#!/usr/bin/env bash
set -euo pipefail
fail() { echo "postgres-auth: $*" >&2; exit 1; }
if ! podman exec trachuan-postgres /usr/local/bin/postgres-admin.sh /usr/local/bin/wait-postgres.sh; then
 fail 'database readiness failed'
fi
if ! portal_login=$(podman exec --env PGCONNECT_TIMEOUT=5 trachuan-postgres /usr/local/bin/postgres-admin.sh \
 psql -X -w -A -t --host 127.0.0.1 --port 5432 --username postgres --dbname postgres \
 --command "SELECT rolcanlogin FROM pg_catalog.pg_roles WHERE rolname = 'auth_admin_portal'" 2>/dev/null); then
 fail 'cannot inspect portal role'
fi
case $portal_login in
 '') portal='portal role absent' ;;
 f) portal='portal role cannot log in' ;;
 t) portal='cross-database portal connections rejected' ;;
 *) fail 'cannot inspect portal role' ;;
esac
for host in 127.0.0.1 /var/run/postgresql; do
 if ! result=$(podman exec --env PGCONNECT_TIMEOUT=5 trachuan-postgres /usr/local/bin/postgres-admin.sh \
  psql -X -w -A -t --host "$host" --port 5432 --username postgres --dbname postgres --command 'SELECT 1' 2>/dev/null); then
  fail 'authenticated administration connection failed'
 fi
 [[ $result == 1 ]] || fail 'unexpected administration response'
 if [[ $portal_login == t ]]; then
  if result=$(podman exec --env PGPASSWORD= --env PGPASSFILE=/dev/null \
   --env PGCONNECT_TIMEOUT=5 --env LC_ALL=C \
   trachuan-postgres psql -X -w -A -t --host "$host" --port 5432 \
   --username auth_admin_portal --dbname postgres --command 'SELECT 1' 2>&1); then
   fail 'portal role reached another database'
  fi
  [[ $result == *'pg_hba.conf rejects connection'* ]] || fail 'portal role was not rejected by HBA'
 fi
 if result=$(podman exec --env PGPASSWORD= --env PGPASSFILE=/dev/null \
  --env PGCONNECT_TIMEOUT=5 --env LC_ALL=C \
  trachuan-postgres psql -X -w -A -t --host "$host" --port 5432 \
  --username postgres --dbname postgres --command 'SELECT 1' 2>&1); then
  fail 'passwordless administration connection was accepted'
 fi
 [[ $result == *'no password supplied'* ]] || fail 'failure was not a missing-password rejection'
done
if ! errors=$(podman exec --env PGCONNECT_TIMEOUT=5 trachuan-postgres /usr/local/bin/postgres-admin.sh \
 psql -X -w -A -t --host 127.0.0.1 --port 5432 --username postgres --dbname postgres \
 --command 'SELECT pg_catalog.count(*) FROM pg_catalog.pg_hba_file_rules WHERE error IS NOT NULL' 2>/dev/null); then
 fail 'cannot inspect HBA rules'
fi
[[ $errors == 0 ]] || fail 'HBA file has errors'
echo "postgres-auth: authenticated TCP and socket work; passwordless connections rejected; $portal"
