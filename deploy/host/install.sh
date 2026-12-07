#!/usr/bin/env bash
set -euo pipefail
cd /
fail() { echo "install: $*" >&2; exit 1; }
[[ $(id -u) == 0 ]] || fail 'run with sudo from the opc account'
acquire_deploy_lock() {
 local path=/run/trachuan-deploy.lock
 [[ ${TRACHUAN_DEPLOY_LOCK_FD+x} ]] || return 0
 [[ $TRACHUAN_DEPLOY_LOCK_FD =~ ^[0-9]+$ ]] || return 1
 deploy_lock_fd=$TRACHUAN_DEPLOY_LOCK_FD
 python3 -I -c 'import os, stat, sys
fd = os.fstat(int(sys.argv[1]))
path = os.stat(sys.argv[2], follow_symlinks=False)
if not stat.S_ISREG(path.st_mode) or path.st_uid != os.geteuid() or stat.S_IMODE(path.st_mode) != 0o600 or (fd.st_dev, fd.st_ino) != (path.st_dev, path.st_ino):
    raise SystemExit(1)' "$deploy_lock_fd" "$path" || return 1
 flock -x "$deploy_lock_fd"
}
acquire_deploy_lock || fail 'cannot acquire deploy lock'
[[ $# == 1 ]] || fail 'usage: install.sh bundle-directory'
bundle=$(realpath "$1")
[[ -d $bundle/quadlet && -f $bundle/images.env ]] || fail 'incomplete host bundle'
mountpoint -q /srv/trachuan/data || fail 'mount /srv/trachuan/data first; follow docs/runbooks/data-volume.md'
# shellcheck source=/dev/null
source /etc/os-release
[[ $ID == ol && $VERSION_ID == 9.8 && $(uname -m) == aarch64 ]] || fail 'requires Oracle Linux 9.8 arm64'
[[ $(stat -fc %T /sys/fs/cgroup) == cgroup2fs ]] || fail 'cgroup v2 is required'

bash "$bundle/updater/install-packages.sh"
version=$(podman --version | awk '{print $3}')
[[ $(printf '%s\n' 4.4 "$version" | sort -V | head -1) == 4.4 ]] || fail 'Podman >= 4.4 is required'
[[ $(getenforce) == Enforcing ]] || fail 'SELinux must be enforcing'

if ! id trachuan >/dev/null 2>&1; then
 useradd --create-home --shell /bin/bash trachuan
fi
if ! id trachuan-metrics >/dev/null 2>&1; then
 useradd --system --no-create-home --shell /sbin/nologin trachuan-metrics
fi
if ! id trachuan-watch >/dev/null 2>&1; then
 useradd --system --no-create-home --shell /sbin/nologin trachuan-watch
fi
[[ $(getent passwd trachuan | cut -d: -f6) == /home/trachuan ]] || fail 'unexpected trachuan home'
for kind in uid gid; do
 file=/etc/sub${kind}
 if ! awk -F: '$1 == "trachuan" && $3 >= 65536 {found=1} END {exit !found}' "$file"; then
  if awk -F: '$1 == "trachuan" {found=1} END {exit !found}' "$file"; then
   fail "existing subordinate $kind range is too small; owner recovery required"
  fi
  start=$(awk -F: 'BEGIN {nextid=100000} NF==3 {end=$2+$3; if (end>nextid) nextid=end} END {print nextid}' "$file")
  usermod "--add-sub${kind}s" "$start-$((start + 65535))" trachuan
 fi
done
install -d -m 0755 /etc/systemd/system/user@.service.d
printf '[Service]\nDelegate=cpu cpuset io memory pids\n' >/etc/systemd/system/user@.service.d/delegate.conf
systemctl daemon-reload
loginctl enable-linger trachuan
uid=$(id -u trachuan)
systemctl start "user@$uid.service"
as_user() {
 python3 -I -c 'import os, sys; sys.path.insert(0, sys.argv[1]); from updater.deploy_user import UserCommand, wrap; args = wrap(UserCommand(sys.argv[2], sys.argv[3:])); os.execv(args[0], args)' "$bundle" "$@"
}
user_file_program=$(<"$bundle/updater/deploy_transfer.py")
[[ $(as_user podman info --format '{{.Host.CgroupsVersion}}') == v2 ]] || fail 'rootless Podman requires cgroup v2'
controllers=$(<"/sys/fs/cgroup/user.slice/user-$uid.slice/user@$uid.service/cgroup.controllers")
for controller in cpu cpuset io memory pids; do
 [[ " $controllers " == *" $controller "* ]] || fail "cgroup controller $controller is not delegated; restart user@$uid.service"
done

printf '%s\n' 'net.ipv4.ip_unprivileged_port_start=80' 'kernel.core_pattern=|/bin/false' >/etc/sysctl.d/90-trachuan.conf
sysctl -p /etc/sysctl.d/90-trachuan.conf >/dev/null
systemctl enable --now firewalld
for service in http https; do
 firewall-cmd --permanent --query-service="$service" >/dev/null || firewall-cmd --permanent --add-service="$service"
done
firewall-cmd --permanent --query-port=443/udp >/dev/null || firewall-cmd --permanent --add-port=443/udp
subuid=$(awk -F: '$1 == "trachuan" {count++; start=$2; size=$3} END {if (count != 1 || start !~ /^[0-9]+$/ || size !~ /^[0-9]+$/ || size < 1) exit 1; printf "%.0f-%.0f", start, start + size - 1}' /etc/subuid) || fail 'expected one valid subordinate uid range'
for owner in "$uid" "$subuid"; do
 rule=(ipv4 filter OUTPUT 0 -d 169.254.169.254 -p tcp --dport 80 -m owner --uid-owner "$owner" -j REJECT)
 firewall-cmd --permanent --direct --query-rule "${rule[@]}" >/dev/null || firewall-cmd --permanent --direct --add-rule "${rule[@]}"
done
firewall-cmd --reload

install -d -o root -g root -m 0755 /srv/trachuan
for dir in /srv/trachuan/data/postgres /srv/trachuan/data/pgbackrest /srv/trachuan/data/restore-check; do
 [[ -d $dir ]] || install -d -o trachuan -g trachuan -m 0700 "$dir"
done
install -d -o root -g root -m 0755 /srv/trachuan/host
install -d -o trachuan -g trachuan -m 0755 /srv/trachuan/host/quadlet
install -d -o root -g root -m 0755 /usr/local/libexec/trachuan
[[ ! -L /usr/local/libexec/trachuan && ! -L /usr/local/libexec/trachuan/publish-metrics.py ]] || fail 'symlink in the metrics publisher path'
install -o root -g root -m 0644 "$bundle/metrics/publish-metrics.py" /usr/local/libexec/trachuan/publish-metrics.py
[[ ! -L /usr/local/libexec/trachuan/watch && ! -L /usr/local/libexec/trachuan/watch.py ]] || fail 'symlink in the watch installation path'
install -d -o root -g root -m 0755 /usr/local/libexec/trachuan/watch
install -o root -g root -m 0644 "$bundle/watch/watch.py" /usr/local/libexec/trachuan/watch.py
for module in __init__.py delivery.py messages.py network.py observations.py runtime.py signals.py storage.py; do
 [[ ! -L /usr/local/libexec/trachuan/watch/$module ]] || fail 'symlink in the watch module path'
 install -o root -g root -m 0644 "$bundle/watch/$module" "/usr/local/libexec/trachuan/watch/$module"
done
for unit in trachuan-metrics.service trachuan-metrics.timer trachuan-watch.service trachuan-watch.timer; do
 install -o root -g root -m 0644 "$bundle/systemd/$unit" "/etc/systemd/system/$unit"
done
[[ -d /srv/trachuan/state ]] || install -d -o root -g root -m 0755 /srv/trachuan/state
[[ -d /srv/trachuan/state/backup ]] || install -d -o trachuan -g trachuan -m 0750 /srv/trachuan/state/backup
setfacl -m u:trachuan:--x,u:trachuan-metrics:--x,u:trachuan-watch:--x /srv/trachuan/state
setfacl -m u:trachuan-metrics:r-x,d:u:trachuan-metrics:r-x,u:trachuan-watch:r-x,d:u:trachuan-watch:r-x /srv/trachuan/state/backup
for job in full diff verify health restore-check; do
 [[ ! -f /srv/trachuan/state/backup/$job.json ]] || setfacl -m u:trachuan-metrics:r--,u:trachuan-watch:r-- "/srv/trachuan/state/backup/$job.json"
done
[[ -e /srv/trachuan/state/backup/backup.lock ]] || install -o trachuan -g trachuan -m 0600 /dev/null /srv/trachuan/state/backup/backup.lock
for dir in /etc/trachuan /srv/trachuan/bundles /usr/local/libexec/trachuan/bin; do
 [[ ! -L $dir ]] || fail 'symlink in the updater installation path'
 install -d -o root -g root -m 0755 "$dir"
done
[[ ! -L /var/lib/trachuan-deploy ]] || fail 'symlink in updater state path'
install -d -o root -g root -m 0700 /var/lib/trachuan-deploy
install -d -o root -g root -m 0750 /srv/trachuan/state/deploy /var/log/trachuan
setfacl -m u:trachuan:--x /var/log/trachuan
[[ -e /var/log/trachuan/backup.log ]] || install -o trachuan -g trachuan -m 0640 /dev/null /var/log/trachuan/backup.log
[[ ! -L /var/log/trachuan/backup.log && -f /var/log/trachuan/backup.log ]] || fail 'expected a regular backup log'
chown trachuan:trachuan /var/log/trachuan/backup.log
chmod 0640 /var/log/trachuan/backup.log
setfacl -m u:trachuan-metrics:r-x,d:u:trachuan-metrics:r-x /srv/trachuan/state/deploy
setfacl -m u:trachuan-watch:--x /var/log/trachuan
setfacl -m u:trachuan-watch:r-x,d:u:trachuan-watch:r-x /srv/trachuan/state/deploy
for file in result.json release.json release-frameworks.json secrets.json; do
 [[ ! -f /srv/trachuan/state/deploy/$file ]] || setfacl -m u:trachuan-metrics:r--,u:trachuan-watch:r-- "/srv/trachuan/state/deploy/$file"
done
for dir in /srv/trachuan/state/watch /var/log/trachuan/watch; do
 [[ ! -L $dir ]] || fail 'symlink in the watch state or log path'
 install -d -o trachuan-watch -g trachuan-watch -m 0750 "$dir"
done
setfacl -m u:trachuan-metrics:r-x,d:u:trachuan-metrics:r-- /srv/trachuan/state/watch
[[ ! -f /srv/trachuan/state/watch/result.json ]] || setfacl -m u:trachuan-metrics:r-- /srv/trachuan/state/watch/result.json
python3 -I "$bundle/updater/publish.py" policy "$bundle/deploy-policy.json" /etc/trachuan/deploy-policy.json
install -o root -g root -m 0644 "$bundle/logrotate-trachuan" /etc/logrotate.d/trachuan
bash "$bundle/updater/install-updater.sh" "$bundle/updater" /usr/local/libexec/trachuan
install_admin_runtime() {
 local mapped_uid mapped_gid content config helper staged
 mapped_uid=$(as_user podman unshare cat /proc/self/uid_map | awk '$1 <= 65532 && 65532 < $1 + $3 { n++; value=$2 + 65532 - $1 } END { if (n != 1) exit 1; printf "%.0f", value }')
 mapped_gid=$(as_user podman unshare cat /proc/self/gid_map | awk '$1 <= 65532 && 65532 < $1 + $3 { n++; value=$2 + 65532 - $1 } END { if (n != 1) exit 1; printf "%.0f", value }')
 [[ $mapped_uid =~ ^[0-9]+$ && $mapped_gid =~ ^[0-9]+$ ]] || fail 'invalid admin mapped identity'
 [[ -f $bundle/tmpfiles/trachuan-admin.conf && ! -L $bundle/tmpfiles/trachuan-admin.conf ]] || fail 'invalid admin tmpfiles source'
 config=/etc/tmpfiles.d/trachuan-admin.conf
 helper=/usr/local/libexec/trachuan/ingress-hold.py
 [[ ! -L $config && ! -L /srv/trachuan/state/holds ]] || fail 'unsafe admin runtime path'
 content=$(<"$bundle/tmpfiles/trachuan-admin.conf")
 content=${content//@ADMIN_UID@/$mapped_uid}
 content=${content//@ADMIN_GID@/$mapped_gid}
 [[ ! $content =~ @[A-Z_]+@ ]] || fail 'unknown admin tmpfiles placeholder'
 staged=$(mktemp "${config}.XXXXXX")
 printf '%s\n' "$content" >"$staged"
 chmod 0644 "$staged"
 mv -f "$staged" "$config"
 install -d -m 0755 /srv/trachuan/state/holds
 python3 -I "$helper" reconcile
 if semanage fcontext -l -C | awk '$1 == "/var/run/trachuan-admin(/.*)?" {found=1} END {exit !found}'; then
  semanage fcontext -m -t container_file_t -r s0 '/var/run/trachuan-admin(/.*)?'
 else
  semanage fcontext -a -t container_file_t -r s0 '/var/run/trachuan-admin(/.*)?'
 fi
 systemd-tmpfiles --create "$config"
 restorecon -RF /run/trachuan-admin
}
install_admin_runtime
command -v curl >/dev/null || fail 'curl is required to install pinned tools'
bash "$bundle/updater/install-tools.sh" /usr/local/libexec/trachuan/bin
for unit in trachuan-deploy.service trachuan-deploy.timer; do
 python3 -I "$bundle/updater/publish.py" file "$bundle/systemd/$unit" "/etc/systemd/system/$unit"
done
systemctl daemon-reload
systemctl enable --now trachuan-metrics.timer trachuan-watch.timer
if [[ -f /etc/trachuan/deploy-mode && ! -L /etc/trachuan/deploy-mode ]]; then
 systemctl enable --now trachuan-deploy.timer
fi
install -d -o root -g root -m 0755 /etc/pgbackrest
install -o root -g root -m 0644 "$bundle/pgbackrest.conf" /etc/pgbackrest/pgbackrest.conf
install -d -o trachuan -g trachuan -m 0755 /srv/trachuan/host/systemd
install -d -o trachuan -g trachuan -m 0755 /srv/trachuan/models /srv/trachuan/models/vi_v2-bundle
for script in bootstrap.sh grant-corpus.sh provision-activator.sh wait-healthy.sh render-units.sh \
 pgbackrest-entrypoint.sh backup-job.sh restore-check.sh restore-auth.sh \
 postgres-admin.sh wait-postgres.sh check-postgres-auth.sh repair-postgres-auth.sh client-address-log.sh auth-psql.sh; do
 install -o trachuan -g trachuan -m 0755 "$bundle/$script" "/srv/trachuan/host/$script"
done
for script in backup.py backup_process.py backup_result.py backup_status.py; do
 install -o trachuan -g trachuan -m 0644 "$bundle/$script" "/srv/trachuan/host/$script"
done
for config in Caddyfile client-address-check.caddy; do
 install -o trachuan -g trachuan -m 0644 "$bundle/$config" "/srv/trachuan/host/$config"
done
for config in images.env server.env web.env; do
 if [[ ! -e /srv/trachuan/host/$config ]]; then
  install -o trachuan -g trachuan -m 0644 "$bundle/$config" "/srv/trachuan/host/$config"
 fi
done
prune_connector() {
 local host_unit=/srv/trachuan/host/quadlet/trachuan-cloudflared.container
 local user_unit=/home/trachuan/.config/containers/systemd/trachuan-cloudflared.container
 local load_state
 [[ ! -L $bundle/quadlet/trachuan-cloudflared.container ]] || fail 'unsafe connector template'
 [[ ! -e $bundle/quadlet/trachuan-cloudflared.container ]] || return 0
 for file in "$host_unit" "$user_unit"; do
  [[ ! -L $file && ! -d $file ]] || fail 'unsafe connector unit'
 done
 if [[ -e $host_unit || -e $user_unit ]]; then
  load_state=$(as_user systemctl --user show --property=LoadState --value trachuan-cloudflared.service)
  case $load_state in
   loaded) as_user systemctl --user stop trachuan-cloudflared.service ;;
   not-found) ;;
   *) fail 'invalid connector unit state' ;;
  esac
  rm -f "$host_unit" "$user_unit"
  as_user systemctl --user daemon-reload
 fi
}
prune_connector
rm -f /srv/trachuan/host/quadlet/trachuan.network /srv/trachuan/host/quadlet/trachuan-db.network \
 /srv/trachuan/host/quadlet/trachuan-postgres.volume \
 /home/trachuan/.config/containers/systemd/trachuan-postgres.volume
for template in "$bundle"/systemd/*; do
 case ${template##*/} in trachuan-deploy.*|trachuan-metrics.*|trachuan-watch.*) continue ;; esac
 as_user python3 -I -c "$user_file_program" "/srv/trachuan/host/systemd/${template##*/}" 0644 <"$template"
done
for template in "$bundle"/quadlet/*; do
 as_user python3 -I -c "$user_file_program" "/srv/trachuan/host/quadlet/${template##*/}" 0644 <"$template"
done
if ! semanage fcontext -l -C | awk '$1 == "/srv/trachuan(/.*)?" {found=1} END {exit !found}'; then
 semanage fcontext -a -t container_file_t '/srv/trachuan(/.*)?'
fi
restorecon -RF /srv/trachuan
if ! semanage fcontext -l -C | awk '$1 == "/etc/pgbackrest(/.*)?" {found=1} END {exit !found}'; then
 semanage fcontext -a -t container_file_t '/etc/pgbackrest(/.*)?'
fi
restorecon -RF /etc/pgbackrest
install -d -o trachuan -g trachuan -m 0755 /home/trachuan/.config /home/trachuan/.config/containers /home/trachuan/.config/containers/systemd /home/trachuan/.config/systemd/user
as_user bash /srv/trachuan/host/render-units.sh /srv/trachuan/host/images.env /home/trachuan/.config/containers/systemd /home/trachuan/.config/systemd/user
as_user systemctl --user daemon-reload
for unit in trachuan-caddy-data-volume trachuan-caddy-config-volume trachuan-postgres \
 trachuan-migrate trachuan-queryembed trachuan-server trachuan-web trachuan-caddy; do
 [[ $(as_user systemctl --user show --property=LoadState --value "$unit.service") == loaded ]] || fail "Quadlet cannot load $unit.service; upgrade Podman from OL9 repositories"
done
for kind in full diff verify health restore-check; do
 as_user systemctl --user enable "trachuan-backup-$kind.timer"
done
echo 'install: bundle installed; create secrets and provision the model before starting services'
