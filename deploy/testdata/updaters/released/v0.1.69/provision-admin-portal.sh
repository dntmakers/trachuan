#!/usr/bin/env bash
set +x
set -euo pipefail
fail() {
 echo "provision-admin-portal: $*" >&2
 exit 1
}
admin() {
 PGOPTIONS='-c log_statement=none -c log_min_error_statement=panic -c log_min_duration_statement=-1 -c log_min_duration_sample=-1 -c track_activities=off -c password_encryption=scram-sha-256 -c search_path=pg_catalog -c statement_timeout=30s -c lock_timeout=5s' \
 timeout --signal=TERM --kill-after=5s 60s psql -X -q -A -t --no-password --set ON_ERROR_STOP=1 \
  --host /var/run/postgresql --port 5432 --username postgres "$@"
}
staged=
hba_input=
cleanup() {
 local status=$?
 trap - EXIT HUP INT TERM
 if (( status != 0 )); then
  admin --dbname postgres --command 'ALTER ROLE auth_admin_portal NOLOGIN' >/dev/null 2>&1 || true
 fi
 [[ -z $staged ]] || rm -f -- "$staged"
 [[ -z $hba_input ]] || rm -f -- "$hba_input"
 unset ADMIN_PORTAL_DB_PASSWORD
 exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
[[ $# == 2 && ( $1 == allow || $1 == check ) ]] || { echo 'provision-admin-portal: usage: allow|check HBA_FILE' >&2; exit 2; }
[[ $2 =~ ^/var/run/postgresql/\.admin-portal-hba\.[0-9a-f]{32}$ && -f $2 && ! -L $2 ]] || fail 'invalid staged HBA'
[[ $(stat -c '%u:%a' -- "$2") == "$(id -u):600" ]] || fail 'invalid staged HBA ownership or mode'
hba_input=$2
pgdata=${PGDATA:?PGDATA must name the PostgreSQL data directory}
IFS= read -r encoded_password || fail 'missing password line'
sql=$(cat)
export ADMIN_PORTAL_DB_PASSWORD
ADMIN_PORTAL_DB_PASSWORD=$(printf '%s' "$encoded_password" | base64 -d) || fail 'invalid password line'
unset encoded_password
[[ -n $ADMIN_PORTAL_DB_PASSWORD ]] || fail 'empty password'
portal() {
 PGPASSWORD=$ADMIN_PORTAL_DB_PASSWORD PGREQUIREAUTH=scram-sha-256 PGPASSFILE=/dev/null PGCONNECT_TIMEOUT=5 LC_ALL=C \
 PGOPTIONS='-c search_path=pg_catalog' timeout --signal=TERM --kill-after=5s 30s psql -X -q -A -t --no-password \
  --set ON_ERROR_STOP=1 --host 127.0.0.1 --port 5432 --username auth_admin_portal --dbname auth "$@"
}
denied() {
 local host output
 for host in 127.0.0.1 /var/run/postgresql; do
  for _ in $(seq 50); do
   if output=$(env -u PGPASSWORD PGPASSFILE=/dev/null PGCONNECT_TIMEOUT=5 LC_ALL=C \
    psql -X -w -A -t --host "$host" --port 5432 --username auth_admin_portal --dbname postgres --command 'SELECT 1' 2>&1); then
    fail 'portal role reached another database'
   fi
   [[ $output != *'pg_hba.conf rejects connection'* ]] || continue 2
   sleep 0.1
  done
  fail 'portal role was not rejected by HBA'
 done
}
live=$(admin --dbname postgres --command 'SHOW hba_file') || fail 'cannot read hba_file'
[[ $live == "$pgdata/pg_hba.conf" && -f $live && ! -L $live ]] || fail 'unexpected hba_file'
[[ $(realpath -e -- "$live") == "$(realpath -e -- "$pgdata")/pg_hba.conf" ]] || fail 'unexpected hba_file target'
staged=$(mktemp "$pgdata/.pg_hba.XXXXXX")
cp -- "$hba_input" "$staged" || fail 'cannot stage HBA'
chmod 0600 "$staged"
changed=0
cmp -s "$staged" "$live" || changed=1
login=$(admin --dbname postgres --command "SELECT rolcanlogin FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_admin_portal'")
reset=off
if [[ $changed == 1 || $login != t ]]; then
 [[ $1 == allow ]] || { echo 'provision-admin-portal: operator hold required' >&2; exit 75; }
 reset=on
fi
provisioned=0
if [[ $reset == off ]]; then
 if output=$(admin --dbname auth --set login_off=off --set check_policy=on <<<"$sql" 2>&1); then
  provisioned=1
 elif [[ $output == *'portal operator hold required'* ]]; then
  [[ $1 == allow ]] || { echo 'provision-admin-portal: operator hold required' >&2; exit 75; }
  reset=on
 else
  fail 'role provisioning failed'
 fi
fi
if [[ $reset == on && $login == t ]]; then
 admin --dbname postgres --command 'ALTER ROLE auth_admin_portal NOLOGIN' >/dev/null || fail 'cannot disable login'
fi
if [[ $provisioned == 0 ]]; then
 admin --dbname auth --set login_off=on --set check_policy=off <<<"$sql" >/dev/null 2>&1 || fail 'role provisioning failed'
fi
unset output
[[ $changed == 0 ]] || mv -f "$staged" "$live"
pg_ctl reload -D "$pgdata" >/dev/null || fail 'reload failed'
errors=$(admin --dbname postgres --command 'SELECT pg_catalog.count(*) FROM pg_catalog.pg_hba_file_rules WHERE error IS NOT NULL')
[[ $errors == 0 ]] || fail 'HBA has errors'
rules=$(admin --dbname postgres --field-separator '|' --command "SELECT type, pg_catalog.array_to_string(database, ','), pg_catalog.array_to_string(user_name, ','), coalesce(address, ''), coalesce(netmask, ''), auth_method FROM pg_catalog.pg_hba_file_rules ORDER BY rule_number LIMIT 5")
expected='local|auth|auth_admin_portal|||scram-sha-256
host|auth|auth_admin_portal|127.0.0.1|255.255.255.255|scram-sha-256
host|auth|auth_admin_portal|::1|ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff|scram-sha-256
local|all|auth_admin_portal|||reject
host|all|auth_admin_portal|all||reject'
[[ $rules == "$expected" ]] || fail 'unexpected HBA first-match order'
denied
if [[ $reset == on ]]; then
 admin --dbname postgres --command 'ALTER ROLE auth_admin_portal LOGIN' >/dev/null || fail 'cannot enable login'
fi
[[ $(portal --command 'SELECT 1') == 1 ]] || fail 'portal authentication failed'
denied
for statement in 'CREATE TEMP TABLE portal_probe ()' \
 'SELECT note FROM public.framework_entitlement LIMIT 0' \
 'SELECT note FROM public.framework_entitlement_event LIMIT 0' \
 'SELECT FROM public.account LIMIT 0' \
 'SELECT FROM public.goose_db_version LIMIT 0' \
 "SELECT pg_catalog.nextval('public.framework_entitlement_id_seq')"; do
 if output=$(portal --command "$statement" 2>&1); then
  fail 'portal privilege probe was allowed'
 fi
 [[ $output == *'permission denied'* ]] || fail 'portal privilege probe failed for another reason'
done
unset ADMIN_PORTAL_DB_PASSWORD
echo 'provision-admin-portal: ok'
