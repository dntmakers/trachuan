#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
[[ $# == 2 || $# == 3 ]] || { echo 'usage: render-units.sh images.env destination [user-unit-destination]' >&2; exit 1; }
pins=$1
destination=$2
user_destination=${3:-$destination}
templates=${QUADLET_TEMPLATES:-$here/quadlet}
policy=${DEPLOY_POLICY:-/etc/trachuan/deploy-policy.json}
fail() { echo "render-units: $*" >&2; exit 1; }
refuse() { echo "render-units: $*" >&2; exit 65; }
policy_failed() { [[ $1 != 65 ]] || refuse "$2"; fail "$2"; }
[[ -f $pins && ! -L $pins ]] || refuse 'expected a regular images.env'
[[ -f $policy && ! -L $policy ]] || refuse 'expected a regular deploy policy'
names=$(python3 -I -c 'import json, sys
def integer(value):
    if len(value.lstrip("-")) > 4300:
        raise ValueError("JSON integer too long")
    return int(value)
try:
    policy = json.load(open(sys.argv[1], "rb"), parse_int=integer)
    for repository in policy["repositories"]:
        images = policy["images"][repository]
        print(images["server"], images["web"], images["queryembed"], policy["upstream"]["caddy"], images["postgres"])
except (ValueError, KeyError, TypeError, AttributeError):
    raise SystemExit(65)' "$policy") || policy_failed $? 'unreadable deploy policy'
cloudflared_repo=$(python3 -I -c 'import json, sys
def integer(value):
    if len(value.lstrip("-")) > 4300:
        raise ValueError("JSON integer too long")
    return int(value)
try:
    print(json.load(open(sys.argv[1], "rb"), parse_int=integer)["upstream"].get("cloudflared", ""))
except (ValueError, KeyError, TypeError, AttributeError):
    raise SystemExit(65)' "$policy") || policy_failed $? 'unreadable deploy policy'
for key in SERVER_IMAGE WEB_IMAGE QUERYEMBED_IMAGE CADDY_IMAGE POSTGRES_IMAGE CLOUDFLARED_IMAGE; do
 printf -v "$key" '%s' ''
done
while IFS= read -r line || [[ -n $line ]]; do
 [[ -n $line && $line != \#* ]] || continue
 [[ $line == *=* ]] || refuse 'invalid image assignment'
 key=${line%%=*}
 value=${line#*=}
 case $key in
  SERVER_IMAGE|WEB_IMAGE|QUERYEMBED_IMAGE|CADDY_IMAGE|POSTGRES_IMAGE|CLOUDFLARED_IMAGE) ;;
  *) refuse 'unknown image key' ;;
 esac
 [[ -z ${!key} ]] || refuse "duplicate $key"
 [[ ${value#*@} =~ ^sha256:[0-9a-f]{64}$ ]] || refuse "invalid digest reference for $key"
 printf -v "$key" '%s' "$value"
done <"$pins"
for key in SERVER_IMAGE WEB_IMAGE QUERYEMBED_IMAGE CADDY_IMAGE POSTGRES_IMAGE; do
 [[ -n ${!key} ]] || refuse "missing $key"
done
listed=false
while read -r server web queryembed caddy postgres; do
 if [[ ${SERVER_IMAGE%@*} == "$server" && ${WEB_IMAGE%@*} == "$web" && ${QUERYEMBED_IMAGE%@*} == "$queryembed" &&
  ${CADDY_IMAGE%@*} == "$caddy" && ${POSTGRES_IMAGE%@*} == "$postgres" ]]; then
  listed=true
 fi
done <<<"$names"
[[ $listed == true ]] || refuse 'images do not belong to one policy repository'
[[ ! -L $templates/trachuan-cloudflared.container ]] || refuse 'unsafe cloudflared template'
if [[ -e $templates/trachuan-cloudflared.container ]]; then
 [[ -f $templates/trachuan-cloudflared.container ]] || refuse 'unsafe cloudflared template'
 [[ -n $cloudflared_repo && -n $CLOUDFLARED_IMAGE && ${CLOUDFLARED_IMAGE%@*} == "$cloudflared_repo" ]] || refuse 'missing or invalid cloudflared image'
else
 [[ -z $CLOUDFLARED_IMAGE ]] || refuse 'cloudflared image without unit'
fi
prune_connector=false
if [[ ! -e $templates/trachuan-cloudflared.container && ( -e $destination/trachuan-cloudflared.container || -L $destination/trachuan-cloudflared.container ) ]]; then
 [[ -f $destination/trachuan-cloudflared.container && ! -L $destination/trachuan-cloudflared.container ]] || refuse 'unsafe cloudflared unit'
 prune_connector=true
fi
files=() contents=()
for file in "$templates"/*.container "$templates"/*.volume "$here"/systemd/*.service "$here"/systemd/*.timer; do
 [[ ! -L $file ]] || refuse 'unsafe template'
 [[ -e $file ]] || continue
 [[ -f $file ]] || refuse 'unsafe template'
 content=$(cat "$file")
 for key in SERVER_IMAGE WEB_IMAGE QUERYEMBED_IMAGE CADDY_IMAGE POSTGRES_IMAGE CLOUDFLARED_IMAGE; do
  content=${content//@$key@/${!key}}
 done
 [[ ! $content =~ @[A-Z_]+@ ]] || refuse 'unknown template placeholder'
 case $file in
  *.service|*.timer) target=$user_destination/${file##*/} ;;
  *) target=$destination/${file##*/} ;;
 esac
 [[ ! -L $target && ! -d $target ]] || refuse 'unsafe destination file'
 files+=("$target")
 contents+=("$content")
done
((${#files[@]} > 0)) || refuse 'no templates found'
[[ ! -L $destination && ! -L $user_destination ]] || refuse 'destination must not be a symlink'
for obsolete in trachuan.network trachuan-db.network; do
 [[ ! -L $destination/$obsolete && ! -d $destination/$obsolete ]] || refuse 'unsafe obsolete network unit'
done
mkdir -p "$destination" "$user_destination"
if [[ $prune_connector == true ]]; then
 files+=("$destination/trachuan-cloudflared.container")
fi
for obsolete in trachuan.network trachuan-db.network; do
 files+=("$destination/$obsolete")
done
stages=() backups=() existed=()
rollback=false
reload_attempted=false
cleanup() {
 local status=$? index
 if [[ $rollback == true ]]; then
  for ((index=0; index<${#files[@]}; index++)); do
   if [[ ${existed[index]} == true ]]; then
    if mv -f "${backups[index]}" "${files[index]}"; then
     backups[index]=
    else
     echo "render-units: cannot restore unit; backup retained at ${backups[index]}" >&2
     status=1
    fi
   else
    rm -f "${files[index]}" || { echo "render-units: cannot remove ${files[index]}" >&2; status=1; }
   fi
  done
  if [[ $reload_attempted == true ]]; then
   systemctl --user daemon-reload || { echo 'render-units: cannot reload restored units' >&2; status=1; }
  fi
 fi
 for file in "${stages[@]}"; do
  [[ -z $file ]] || rm -f "$file"
 done
 if [[ $rollback == false ]]; then
  for file in "${backups[@]}"; do
   [[ -z $file ]] || rm -f "$file"
  done
 fi
 exit "$status"
}
trap cleanup EXIT
for ((index=0; index<${#files[@]}; index++)); do
 target=${files[index]}
 stages+=("") backups+=("") existed+=(false)
 if [[ -e $target ]]; then
  [[ -f $target && ! -L $target ]] || refuse 'unsafe destination file'
  backups[index]=$(mktemp "$(dirname "$target")/.unit-backup.XXXXXX")
  cp -p "$target" "${backups[index]}"
  existed[index]=true
 fi
 if ((index < ${#contents[@]})); then
  stages[index]=$(mktemp "$(dirname "$target")/.unit.XXXXXX")
  printf '%s\n' "${contents[index]}" >"${stages[index]}"
  chmod 0644 "${stages[index]}"
 fi
done
if [[ $prune_connector == true ]]; then
 load_state=$(systemctl --user show --property=LoadState --value trachuan-cloudflared.service) || fail 'cannot inspect cloudflared unit'
 case $load_state in
  loaded) systemctl --user stop trachuan-cloudflared.service ;;
  not-found) ;;
  *) fail 'invalid cloudflared unit state' ;;
 esac
fi
rollback=true
for ((index=0; index<${#files[@]}; index++)); do
 if [[ -n ${stages[index]} ]]; then
  mv -f "${stages[index]}" "${files[index]}"
 else
  rm -f "${files[index]}"
 fi
done
if [[ $prune_connector == true ]]; then
 reload_attempted=true
 systemctl --user daemon-reload
fi
rollback=false
