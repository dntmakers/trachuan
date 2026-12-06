#!/usr/bin/env bash
# shellcheck disable=SC2016
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/trachuan-render-test.XXXXXX")
trap 'rm -rf "$work"' EXIT
shipped=$here/deploy-policy.json
python3 -I -c 'import json, sys
p = json.load(open(sys.argv[1]))
assert p["repositories"] == ["dntmakers/trachuan"]
p["repositories"] = ["dannyota/trachuan", "dntmakers/trachuan"]
p["images"]["dannyota/trachuan"] = {k: v.replace("ghcr.io/dntmakers/", "ghcr.io/dannyota/") for k, v in p["images"]["dntmakers/trachuan"].items()}
json.dump(p, open(sys.argv[2], "w"))' "$shipped" "$work/dual.json"
export DEPLOY_POLICY=$work/dual.json
pins=$work/images.env
digest=sha256:$(printf '%064d' 1)
cat >"$pins" <<PINS
SERVER_IMAGE=ghcr.io/dannyota/trachuan-server@$digest
WEB_IMAGE=ghcr.io/dannyota/trachuan-web@$digest
QUERYEMBED_IMAGE=ghcr.io/dannyota/trachuan-queryembed@$digest
CADDY_IMAGE=docker.io/library/caddy@$digest
POSTGRES_IMAGE=ghcr.io/dannyota/trachuan-postgres@$digest
PINS
bash "$here/render-units.sh" "$pins" "$work/units"
grep -qxF "Image=ghcr.io/dannyota/trachuan-server@$digest" "$work/units/trachuan-server.container"
grep -qxF "RequiresMountsFor=/srv/trachuan/data" "$work/units/trachuan-postgres.container"
grep -qxF "ExecStartPre=/usr/bin/mountpoint -q /srv/trachuan/data" "$work/units/trachuan-postgres.container"
grep -qxF "Volume=/srv/trachuan/data/postgres:/var/lib/postgresql:Z,U" "$work/units/trachuan-postgres.container"
grep -Fq 'archive_command=pgbackrest --stanza=trachuan archive-push %%p' "$work/units/trachuan-postgres.container"
[[ ! -e $work/units/trachuan-postgres.volume ]]
if grep -RE '@[A-Z_]+@' "$work/units"; then exit 1; fi
cp "$work/units/trachuan-server.container" "$work/before"
for attack in tag duplicate missing repository shell; do
 cp "$pins" "$work/bad.env"
 case $attack in
  tag) sed 's|trachuan-server@.*|trachuan-server:latest|' "$pins" >"$work/bad.env" ;;
  duplicate) head -1 "$pins" >>"$work/bad.env" ;;
  missing) sed '/^SERVER_IMAGE=/d' "$pins" >"$work/bad.env" ;;
  repository) sed 's|dannyota/trachuan-server|attacker/trachuan-server|' "$pins" >"$work/bad.env" ;;
  shell) printf '\nEVIL=%s(touch %s)\n' '$' "$work/executed" >>"$work/bad.env" ;;
 esac
 if bash "$here/render-units.sh" "$work/bad.env" "$work/units"; then
  echo "accepted $attack" >&2; exit 1
 fi
 cmp "$work/before" "$work/units/trachuan-server.container"
 [[ ! -e $work/executed ]]
done
mkdir "$work/templates"
printf '[Container]\nImage=@UNKNOWN_IMAGE@\n' >"$work/templates/bad.container"
if QUADLET_TEMPLATES="$work/templates" bash "$here/render-units.sh" "$pins" "$work/units"; then
 echo 'accepted unknown template placeholder' >&2; exit 1
fi
[[ ! -e $work/units/bad.container ]]
sed 's|ghcr.io/dannyota/|ghcr.io/dntmakers/|' "$pins" >"$work/moved.env"
bash "$here/render-units.sh" "$work/moved.env" "$work/dual-moved"
grep -qxF "Image=ghcr.io/dntmakers/trachuan-server@$digest" "$work/dual-moved/trachuan-server.container"
DEPLOY_POLICY=$shipped bash "$here/render-units.sh" "$work/moved.env" "$work/moved"
grep -qxF "Image=ghcr.io/dntmakers/trachuan-server@$digest" "$work/moved/trachuan-server.container"
installed=$(python3 -I -B -c 'import sys; sys.path.insert(0, sys.argv[1]); from updater.deploy_store import Paths; print(Paths().policy)' "$here")
grep -qxF "policy=\${DEPLOY_POLICY:-$installed}" "$here/render-units.sh"
ln -s "$shipped" "$work/linked.json"
for name in server web queryembed postgres; do
 sed "s|ghcr.io/dannyota/trachuan-$name@|ghcr.io/dntmakers/trachuan-$name@|" "$pins" >"$work/mixed-$name.env"
done
sed 's|docker.io/library/caddy@|docker.io/library/other@|' "$pins" >"$work/mixed-caddy.env"
short=sha256:$(printf '%063d' 1) long=sha256:$(printf '%065d' 1) upper=sha256:$(printf 'A%063d' 1)
for bad in "$short" "$long" "$upper" "$digest:latest" "x$digest"; do
 index=$((${index:-0} + 1))
 sed "s|^SERVER_IMAGE=.*|SERVER_IMAGE=ghcr.io/dannyota/trachuan-server@$bad|" "$pins" >"$work/digest-$index.env"
done
for attack in mixed-server mixed-web mixed-queryembed mixed-postgres mixed-caddy narrowed missing-policy linked-policy \
 digest-1 digest-2 digest-3 digest-4 digest-5; do
 case $attack in
  mixed-*|digest-*) policy=$DEPLOY_POLICY env=$work/$attack.env ;;
  narrowed) policy=$shipped env=$pins ;;
  missing-policy) policy=$work/absent.json env=$pins ;;
  linked-policy) policy=$work/linked.json env=$pins ;;
 esac
 if DEPLOY_POLICY=$policy bash "$here/render-units.sh" "$env" "$work/units"; then
  echo "accepted $attack" >&2; exit 1
 fi
 cmp "$work/before" "$work/units/trachuan-server.container"
done
mkdir "$work/optional-templates" "$work/optional-units"
printf '[Container]\nImage=@CADDY_IMAGE@\n' >"$work/optional-templates/trachuan-caddy.container"
printf '[Container]\nImage=@CLOUDFLARED_IMAGE@\n' >"$work/optional-units/trachuan-cloudflared.container"
mkdir "$work/bin"
printf '#!/bin/sh\ncase "$*" in *show*) printf "loaded\\n";; esac\n' >"$work/bin/systemctl"
chmod +x "$work/bin/systemctl"
PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"
[[ ! -e $work/optional-units/trachuan-cloudflared.container ]]
python3 -I -c 'import json, sys
p = json.load(open(sys.argv[1]))
p["upstream"]["cloudflared"] = "docker.io/cloudflare/cloudflared"
json.dump(p, open(sys.argv[2], "w"))' "$DEPLOY_POLICY" "$work/optional-policy.json"
printf 'CLOUDFLARED_IMAGE=docker.io/cloudflare/cloudflared@%s\n' "$digest" >>"$work/optional-pins"
cat "$pins" >>"$work/optional-pins"
printf '[Container]\nImage=@CLOUDFLARED_IMAGE@\n' >"$work/optional-templates/trachuan-cloudflared.container"
DEPLOY_POLICY="$work/optional-policy.json" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$work/optional-pins" "$work/optional-units"
grep -qxF "Image=docker.io/cloudflare/cloudflared@$digest" "$work/optional-units/trachuan-cloudflared.container"
for attack in missing-image wrong-image image-without-unit; do
 case $attack in
  missing-image) cp "$pins" "$work/optional-bad.env" ;;
  wrong-image) sed 's|docker.io/cloudflare/cloudflared|docker.io/library/other|' "$work/optional-pins" >"$work/optional-bad.env" ;;
  image-without-unit) cp "$work/optional-pins" "$work/optional-bad.env"; rm "$work/optional-templates/trachuan-cloudflared.container" ;;
 esac
 if DEPLOY_POLICY="$work/optional-policy.json" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$work/optional-bad.env" "$work/optional-units"; then
  echo "accepted $attack" >&2; exit 1
 fi
 grep -qxF "Image=docker.io/cloudflare/cloudflared@$digest" "$work/optional-units/trachuan-cloudflared.container"
done
printf '#!/bin/sh\nexit 1\n' >"$work/bin/systemctl"
if PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"; then
 echo 'accepted connector stop failure' >&2; exit 1
fi
[[ -f $work/optional-units/trachuan-cloudflared.container ]]
printf '#!/bin/sh\ncase "$*" in *show*) printf "not-found\\n";; *stop*) exit 1;; esac\n' >"$work/bin/systemctl"
PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"
[[ ! -e $work/optional-units/trachuan-cloudflared.container ]]
ln -s "$work/missing-template" "$work/optional-templates/trachuan-cloudflared.container"
if QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"; then
 echo 'accepted dangling connector template' >&2; exit 1
fi
rm -f "$work/optional-templates/trachuan-cloudflared.container"
printf 'old connector\n' >"$work/optional-units/trachuan-cloudflared.container"
printf 'old caddy\n' >"$work/optional-units/trachuan-caddy.container"
printf '[Container]\nImage=@UNKNOWN_IMAGE@\n' >"$work/optional-templates/bad.container"
if PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"; then exit 1; fi
grep -qxF 'old connector' "$work/optional-units/trachuan-cloudflared.container"
rm "$work/optional-templates/bad.container"
ln -s "$work/missing-template" "$work/optional-templates/dangling.volume"
if PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"; then exit 1; fi
grep -qxF 'old connector' "$work/optional-units/trachuan-cloudflared.container"
rm "$work/optional-templates/dangling.volume"
printf '#!/bin/sh\ncase "$*" in *show*) printf "not-found\\n";; *daemon-reload*) exit 1;; esac\n' >"$work/bin/systemctl"
if PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units" 2>"$work/reload-error"; then exit 1; fi
grep -qxF 'old connector' "$work/optional-units/trachuan-cloudflared.container"
grep -qxF 'old caddy' "$work/optional-units/trachuan-caddy.container"
grep -Fq 'cannot reload restored units' "$work/reload-error"
printf '#!/bin/sh\ncase "$*" in *show*) printf "not-found\\n";; esac\n' >"$work/bin/systemctl"
printf '#!/bin/sh\nif [ -e "$MV_MARKER" ] && [ ! -e "$MV_MARKER.failed" ]; then touch "$MV_MARKER.failed"; exit 1; fi\ntouch "$MV_MARKER"\nexec /bin/mv "$@"\n' >"$work/bin/mv"
chmod +x "$work/bin/mv"
if MV_MARKER="$work/mv-marker" PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"; then exit 1; fi
grep -qxF 'old connector' "$work/optional-units/trachuan-cloudflared.container"
grep -qxF 'old caddy' "$work/optional-units/trachuan-caddy.container"
rm "$work/bin/mv"
failures=0
printf '#!/bin/sh\ncase "$*" in *show*) printf "not-found\\n";; *daemon-reload*) exit 1;; esac\n' >"$work/bin/systemctl"
printf '#!/bin/sh\ncase "$2" in */.unit-backup.*) exit 1;; esac\nexec /bin/mv "$@"\n' >"$work/bin/mv"
chmod +x "$work/bin/mv"
if PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units" 2>"$work/restore-error"; then exit 1; fi
backup=$(find "$work/optional-units" -name '.unit-backup.*' -type f -exec grep -l '^old caddy$' {} \;)
if [[ -z $backup ]] || ! grep -Fq "$backup" "$work/restore-error"; then
 echo 'restore failure did not retain and report backup' >&2
 failures=1
fi
rm -f "$work/bin/mv" "$work/optional-units"/.unit-backup.*
printf 'old connector\n' >"$work/optional-units/trachuan-cloudflared.container"
printf 'old caddy\n' >"$work/optional-units/trachuan-caddy.container"
printf '#!/bin/sh\ncase "$*" in\n *show*) printf "not-found\\n";;\n *daemon-reload*) cp "$RELOAD_UNIT" "$RELOAD_STATE"; if [ ! -e "$RELOAD_MARKER" ]; then touch "$RELOAD_MARKER"; exit 1; fi;;\nesac\n' >"$work/bin/systemctl"
if RELOAD_UNIT="$work/optional-units/trachuan-caddy.container" RELOAD_STATE="$work/reload-state" RELOAD_MARKER="$work/reload-marker" PATH="$work/bin:$PATH" QUADLET_TEMPLATES="$work/optional-templates" bash "$here/render-units.sh" "$pins" "$work/optional-units"; then exit 1; fi
if ! grep -qxF 'old caddy' "$work/reload-state"; then
 echo 'manager retained new unit after failed reload' >&2
 failures=1
fi
((failures == 0)) || exit 1
echo 'render-units: all checks passed'
