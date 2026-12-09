#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
runtime=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}
[[ -d $runtime && ! -L $runtime ]] || { echo 'client-address-log: user runtime directory is unavailable' >&2; exit 1; }
proof=$runtime/trachuan-caddy-proof
logs=$runtime/trachuan-caddy-proof-logs
active=$proof/client-address-check.caddy
failed='caddy restart failed'
say() {
 echo "client-address-log: $1" >&2
}
prepare() {
 local directory
 for directory in "$proof" "$logs"; do
  if [[ ! -d $directory ]] && ! mkdir -m 0755 "$directory"; then
   return 1
  fi
 done
}
halt() {
 if systemctl --user stop trachuan-caddy.service; then
  say "$1; caddy stopped so client addresses are not logged; no hold or reopen record was written; $2"
 else
  say "$1; caddy may still log client addresses: stopping it failed"
 fi
}
withdraw() {
 if rm -f "$active"; then
  return 0
 fi
 halt 'proof snippet not removed' "remove $active as trachuan, then run disable again"
 return 1
}
settle() {
 local state=0
 systemctl --user is-active --quiet trachuan-caddy.service || state=$?
 if [[ $state == 3 ]]; then
  say "$failed; caddy left to its unit"
 else
  halt "$failed" 'start it as trachuan with systemctl --user start trachuan-caddy.service; if it stays inactive, a hold or the ingress election keeps it closed and their owner reopens it'
 fi
}
disable() {
 local status=0
 if ! withdraw; then
  status=1
 elif ! systemctl --user restart trachuan-caddy.service; then
  settle
  status=1
 fi
 # Podman's user namespace can remove logs owned by Caddy's mapped UID.
 podman unshare sh -c 'rm -f -- "$1"/client-address-check*' sh "$logs" || status=1
 return "$status"
}
case ${1:-} in
 prepare) prepare ;;
 enable)
  prepare || exit 1
  if ! install -m 0644 "$here/client-address-check.caddy" "$active"; then
   withdraw && say 'proof snippet not installed; caddy unchanged'
   exit 1
  fi
  if ! systemctl --user restart trachuan-caddy.service; then
   if disable; then
    say "$failed; proof logging disabled again"
   fi
   exit 1
  fi
  ;;
 disable) disable ;;
 *) echo 'usage: client-address-log.sh prepare|enable|disable' >&2; exit 1 ;;
esac
