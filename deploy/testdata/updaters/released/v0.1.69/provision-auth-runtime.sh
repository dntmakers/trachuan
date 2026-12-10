#!/usr/bin/env bash
set +x
set -euo pipefail
fail() {
 echo "provision-auth-runtime: $*" >&2
 exit 1
}
admin() {
 PGOPTIONS='-c log_statement=none -c log_min_error_statement=panic -c log_min_duration_statement=-1 -c log_min_duration_sample=-1 -c track_activities=off -c password_encryption=scram-sha-256 -c search_path=pg_catalog -c statement_timeout=30s -c lock_timeout=5s' \
 timeout --signal=TERM --kill-after=5s 60s psql -X -q -A -t --no-password --set ON_ERROR_STOP=1 \
  --host /var/run/postgresql --port 5432 --username postgres "$@"
}
runtime() {
 PGPASSWORD=$RUNTIME_DB_PASSWORD PGREQUIREAUTH=scram-sha-256 PGPASSFILE=/dev/null PGCONNECT_TIMEOUT=5 LC_ALL=C \
 PGOPTIONS='-c search_path=pg_catalog' timeout --signal=TERM --kill-after=5s 30s psql -X -q -A -t --no-password \
  --set ON_ERROR_STOP=1 --host 127.0.0.1 --port 5432 --username auth_runtime --dbname auth "$@"
}
staged=
blocking_errors=$(cat <<'SQL'
SELECT pg_catalog.count(*) FROM pg_catalog.pg_file_settings WHERE error IS NOT NULL AND error <> 'setting could not be applied' AND error NOT LIKE 'parameter "%" cannot be changed without restarting the server'
SQL
)
reload_attempts=100
denial_attempts=50
cleanup() {
 local status=$?
 trap - EXIT HUP INT TERM
 [[ -z $staged ]] || rm -f -- "$staged"
 unset RUNTIME_DB_PASSWORD
 exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
read_password() {
 local encoded
 IFS= read -r encoded || fail 'missing password line'
 export RUNTIME_DB_PASSWORD
 RUNTIME_DB_PASSWORD=$(printf '%s' "$encoded" | base64 -d) || fail 'invalid password line'
 [[ -n $RUNTIME_DB_PASSWORD ]] || fail 'empty password'
}
rule_rows() {
 local type database user address method rest
 while IFS=' ' read -r type database user address method rest || [[ -n $type ]]; do
  [[ -z $rest && $type =~ ^(local|host)$ && $database =~ ^[a-z_]+$ && $user =~ ^[a-z_]+$ ]] || return 1
  if [[ $type == local ]]; then
   [[ -z $method && $address =~ ^[a-z0-9-]+$ ]] || return 1
   printf 'local|%s|%s|||%s\n' "$database" "$user" "$address"
   continue
  fi
  [[ $method =~ ^[a-z0-9-]+$ ]] || return 1
  case $address in
   127.0.0.1/32) printf 'host|%s|%s|127.0.0.1|255.255.255.255|%s\n' "$database" "$user" "$method" ;;
   ::1/128) printf 'host|%s|%s|::1|ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff|%s\n' "$database" "$user" "$method" ;;
   all) printf 'host|%s|%s|all||%s\n' "$database" "$user" "$method" ;;
   *) return 1 ;;
  esac
 done
}
reload() {
 pg_ctl reload -D "$pgdata" >/dev/null || fail 'reload failed'
}
confirm_reload() {
 local before _ count
 before=$(admin --dbname postgres --command 'SELECT pg_catalog.clock_timestamp()')
 [[ $before =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}\ [0-9:.]+[+-][0-9]{2}(:[0-9]{2})?$ ]] || fail 'reload not confirmed'
 reload
 for _ in $(seq "$reload_attempts"); do
  [[ $(admin --dbname postgres --command "SELECT coalesce(pg_catalog.pg_conf_load_time() OPERATOR(pg_catalog.>) '$before'::pg_catalog.timestamptz, false)") != t ]] || return 0
  sleep 0.1
 done
 count=$(admin --dbname postgres --command "$blocking_errors")
 if [[ $count =~ ^[1-9][0-9]*$ ]]; then
  echo 'provision-auth-runtime: configuration file error' >&2
  exit 76
 fi
 fail 'reload not confirmed'
}
file_rules() {
 local errors rules
 errors=$(admin --dbname postgres --command 'SELECT pg_catalog.count(*) FROM pg_catalog.pg_hba_file_rules WHERE error IS NOT NULL')
 [[ $errors == 0 ]] || fail 'HBA has errors'
 rules=$(admin --dbname postgres --field-separator '|' --command "SELECT type, pg_catalog.array_to_string(database, ','), pg_catalog.array_to_string(user_name, ','), coalesce(address, ''), coalesce(netmask, ''), auth_method FROM pg_catalog.pg_hba_file_rules ORDER BY rule_number")
 [[ $rules == "$1" ]] || fail 'unexpected HBA rules'
}
hba() {
 local mode=$1 live expected portal word
 [[ $mode == allow || $mode == check ]] || fail 'usage: hba allow|check'
 pgdata=${PGDATA:?PGDATA must name the PostgreSQL data directory}
 staged=$(mktemp "$pgdata/.pg_hba.XXXXXX")
 head -c 4097 >"$staged"
 [[ $(stat -c '%s' -- "$staged") -gt 0 && $(stat -c '%s' -- "$staged") -le 4096 ]] || fail 'invalid HBA size'
 expected=$(rule_rows <"$staged") || fail 'unsupported HBA line'
 live=$(admin --dbname postgres --command 'SHOW hba_file') || fail 'cannot read hba_file'
 [[ $live == "$pgdata/pg_hba.conf" && -f $live && ! -L $live ]] || fail 'unexpected hba_file'
 [[ $(realpath -e -- "$live") == "$(realpath -e -- "$pgdata")/pg_hba.conf" ]] || fail 'unexpected hba_file target'
 if cmp -s "$staged" "$live"; then
  word=reloaded
 else
  if [[ $(head -n 5 "$staged") != "$(head -n 5 "$live")" ]]; then
   portal=$(admin --dbname postgres --command "SELECT rolcanlogin FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_admin_portal'")
   if [[ $portal == t && $mode != allow ]]; then
    echo 'provision-auth-runtime: operator hold required' >&2
    exit 75
   fi
  fi
  chmod 0600 "$staged"
  mv -f "$staged" "$live"
  staged=
  word=installed
 fi
 confirm_reload
 file_rules "$expected"
 echo "provision-auth-runtime: hba $word"
}
disable() {
 admin --dbname postgres >/dev/null <<'SQL' || fail 'cannot disable login'
SELECT 'ALTER ROLE auth_runtime NOLOGIN' FROM pg_catalog.pg_roles
WHERE rolname OPERATOR(pg_catalog.=) 'auth_runtime' AND rolcanlogin \gexec
SQL
 echo 'provision-auth-runtime: disable ok'
}
role() {
 local sql
 read_password
 sql=$(cat)
 admin --dbname postgres >/dev/null <<<"$sql" || fail 'role provisioning failed'
 echo 'provision-auth-runtime: role ok'
}
denied() {
 local host output
 for host in 127.0.0.1 /var/run/postgresql; do
  for _ in $(seq "$denial_attempts"); do
   if output=$(env -u PGPASSWORD PGPASSFILE=/dev/null PGCONNECT_TIMEOUT=5 LC_ALL=C \
    psql -X -w -A -t --host "$host" --port 5432 --username auth_runtime --dbname postgres --command 'SELECT 1' 2>&1); then
    fail 'runtime role reached another database'
   fi
   [[ $output != *'pg_hba.conf rejects connection'* ]] || continue 2
   sleep 0.1
  done
  fail 'runtime role was not rejected by HBA'
 done
}
login() {
 local state output statement
 read_password
 denied
 state=$(admin --dbname postgres --command "SELECT rolcanlogin FROM pg_catalog.pg_roles WHERE rolname OPERATOR(pg_catalog.=) 'auth_runtime'")
 [[ $state == t || $state == f ]] || fail 'runtime role absent'
 if [[ $state == f ]]; then
  admin --dbname postgres --command 'ALTER ROLE auth_runtime LOGIN' >/dev/null || fail 'cannot enable login'
 fi
 if [[ $(runtime --command 'SELECT 1' 2>/dev/null || true) != 1 ]]; then
  admin --dbname postgres >/dev/null <<'SQL' || fail 'cannot set password'
\getenv runtime_password RUNTIME_DB_PASSWORD
SELECT pg_catalog.format('ALTER ROLE auth_runtime PASSWORD %L', :'runtime_password') \gexec
SQL
  [[ $(runtime --command 'SELECT 1' 2>/dev/null || true) == 1 ]] || fail 'runtime authentication failed'
 fi
 denied
 for statement in 'CREATE TEMP TABLE runtime_probe ()' \
  'UPDATE public.corpus_release SET active_db = active_db WHERE false' \
  'SELECT note FROM public.framework_entitlement LIMIT 0' \
  'INSERT INTO public.framework_entitlement_event (actor) VALUES (NULL)' \
  'SELECT FROM public.goose_db_version LIMIT 0' \
  'SELECT FROM public.release_journal LIMIT 0'; do
  if output=$(runtime --command "$statement" 2>&1); then
   fail 'runtime privilege probe was allowed'
  fi
  [[ $output == *'permission denied'* ]] || fail 'runtime privilege probe failed for another reason'
 done
 runtime --command 'SELECT active_db FROM public.corpus_release WHERE false' >/dev/null 2>&1 || fail 'runtime read probe failed'
 echo 'provision-auth-runtime: login ok'
}
case ${1:-} in
 hba) [[ $# == 2 ]] || fail 'usage: hba allow|check'; hba "$2" ;;
 disable) [[ $# == 1 ]] || fail 'usage: disable'; disable ;;
 role) [[ $# == 1 ]] || fail 'usage: role'; role ;;
 login) [[ $# == 1 ]] || fail 'usage: login'; login ;;
 *) fail 'usage: hba allow|check | disable | role | login' ;;
esac
