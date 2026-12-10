#!/usr/bin/env bash
acquire_deploy_lock() {
 local path=/run/trachuan-deploy.lock
 if [[ ${TRACHUAN_DEPLOY_LOCK_FD+x} ]]; then
  [[ $TRACHUAN_DEPLOY_LOCK_FD =~ ^[1-9][0-9]*$ ]] || return 1
  (( TRACHUAN_DEPLOY_LOCK_FD > 2 )) || return 1
  deploy_lock_fd=$TRACHUAN_DEPLOY_LOCK_FD
 else
  python3 -I -c 'import os, stat, sys
fd = os.open(sys.argv[1], os.O_RDONLY | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
info = os.fstat(fd)
os.close(fd)
if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o600:
    raise SystemExit(1)' "$path" 2>/dev/null || return 1
  exec {deploy_lock_fd}<"$path" || return 1
  export TRACHUAN_DEPLOY_LOCK_FD=$deploy_lock_fd
 fi
 python3 -I -c 'import os, stat, sys
fd = os.fstat(int(sys.argv[1]))
path = os.stat(sys.argv[2], follow_symlinks=False)
if not stat.S_ISREG(path.st_mode) or path.st_uid != os.geteuid() or stat.S_IMODE(path.st_mode) != 0o600 or (fd.st_dev, fd.st_ino) != (path.st_dev, path.st_ino):
    raise SystemExit(1)' "$deploy_lock_fd" "$path" || return 1
 flock -n -x "$deploy_lock_fd" || fail 'deploy lock busy'
}
inherit_parent_deploy_lock() {
 local helper descriptor
 helper=$(dirname "${BASH_SOURCE[0]}")/updater/parent_lock.py
 descriptor=$(python3 -I "$helper" find /run/trachuan-deploy.lock "$PPID") || return 0
 exec python3 -I "$helper" borrow /run/trachuan-deploy.lock "$PPID" "$descriptor" bash "$@"
}
as_user() {
 python3 -I -c 'import os, sys; sys.path.insert(0, sys.argv[1]); from updater.deploy_user import UserCommand, wrap; args = wrap(UserCommand(sys.argv[2], sys.argv[3:])); os.execv(args[0], args)' "${bundle:?}" "$@" {deploy_lock_fd}<&-
}
replace_host_file() {
 local source=$1 target=$2 owner=$3 mode=$4 staged
 [[ -f $source && ! -L $source ]] || refuse 'incomplete host bundle'
 [[ ! -d $target ]] || refuse 'unsafe host file target'
 staged=$(mktemp "${target%/*}/.${target##*/}.XXXXXX")
 if ! install -o "$owner" -g "$owner" -m "$mode" "$source" "$staged" || ! sync "$staged" ||
  ! mv -fT "$staged" "$target" || ! sync "${target%/*}"; then
  rm -f "$staged"
  fail "cannot replace $target"
 fi
}
check_host_directory() {
 [[ ! -L $1 && ( ! -e $1 || -d $1 ) ]] || refuse 'unsafe host directory'
}
check_host_file() {
 [[ -f $1 && ! -L $1 ]] || refuse 'incomplete host bundle'
 [[ ! -d $2 ]] || refuse 'unsafe host file target'
}
check_host_bundle() {
 local config kind
 [[ -f $bundle/updater/deploy_transfer.py && ! -L $bundle/updater/deploy_transfer.py ]] || refuse 'incomplete host bundle'
 check_host_directory /srv/trachuan/host
 for kind in systemd quadlet; do
  [[ -d $bundle/$kind && ! -L $bundle/$kind ]] || refuse 'incomplete host bundle'
  check_host_directory "/srv/trachuan/host/$kind"
 done
 for config in images.env server.env web.env; do
  check_host_file "$bundle/$config" "/srv/trachuan/host/$config"
 done
 install_host_files check_host_file
 install_host_templates check
}
install_host_files() {
 local script config place=${1:-replace_host_file}
 for script in bootstrap.sh grant-corpus.sh provision-activator.sh wait-healthy.sh render-units.sh \
  pgbackrest-entrypoint.sh backup-job.sh restore-check.sh restore-auth.sh \
  postgres-admin.sh wait-postgres.sh check-postgres-auth.sh repair-postgres-auth.sh client-address-log.sh auth-psql.sh; do
  "$place" "$bundle/$script" "/srv/trachuan/host/$script" trachuan 0755
 done
 for script in backup.py backup_process.py backup_result.py backup_status.py; do
  "$place" "$bundle/$script" "/srv/trachuan/host/$script" trachuan 0644
 done
 for config in Caddyfile client-address-check.caddy; do
  "$place" "$bundle/$config" "/srv/trachuan/host/$config" trachuan 0644
 done
}
install_host_templates() {
 local program template check=false
 if [[ ${1:-} == check ]]; then check=true; else program=$(<"$bundle/updater/deploy_transfer.py"); fi
 for template in "$bundle"/systemd/*; do
  case ${template##*/} in trachuan-deploy.*|trachuan-metrics.*|trachuan-watch.*|trachuan-ingress-election.*) continue ;; esac
  [[ -f $template && ! -L $template ]] || refuse 'unsafe template'
  [[ ! -d /srv/trachuan/host/systemd/${template##*/} ]] || refuse 'unsafe host file target'
  [[ $check == true ]] || as_user python3 -I -c "$program" "/srv/trachuan/host/systemd/${template##*/}" 0644 <"$template"
 done
 [[ ! -L $bundle/quadlet/trachuan-cloudflared.container ]] || refuse 'unsafe connector template'
 [[ $check == true || -e $bundle/quadlet/trachuan-cloudflared.container ]] || rm -f /srv/trachuan/host/quadlet/trachuan-cloudflared.container
 for template in "$bundle"/quadlet/*; do
  [[ -f $template && ! -L $template ]] || refuse 'unsafe template'
  [[ ! -d /srv/trachuan/host/quadlet/${template##*/} ]] || refuse 'unsafe host file target'
  [[ $check == true ]] || as_user python3 -I -c "$program" "/srv/trachuan/host/quadlet/${template##*/}" 0644 <"$template"
 done
}
render_host_units() {
 as_user bash /srv/trachuan/host/render-units.sh /srv/trachuan/host/images.env /home/trachuan/.config/containers/systemd /home/trachuan/.config/systemd/user
}
