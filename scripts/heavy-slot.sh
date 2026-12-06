#!/usr/bin/env bash
set -uo pipefail

[ $# -gt 0 ] || { echo "usage: scripts/heavy-slot.sh <command> [args...]" >&2; exit 2; }
[ -z "${TRACHUAN_HEAVY_SLOT:-}" ] || exec "$@"
command -v flock >/dev/null || { echo "heavy-slot: flock not found (brew install util-linux)" >&2; exit 2; }

dir=${TRACHUAN_LOCK_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/trachuan/locks}
mkdir -p "$dir" 2>/dev/null || true
slots=${HEAVY_SLOTS:-2}
end=$((SECONDS + ${SLOT_WAIT:-5400}))

while :; do
  for ((i = 1; i <= slots; i++)); do
    lock="$dir/heavy$i.lock"
    [ -e "$lock" ] || : >"$lock" 2>/dev/null || true
    TRACHUAN_HEAVY_SLOT=$i flock -n -E 75 "$lock" "$@"
    rc=$?
    [ "$rc" -ne 75 ] && exit "$rc"
  done
  if [ "$SECONDS" -ge "$end" ]; then
    echo "heavy-slot: no free slot after ${SLOT_WAIT:-5400}s" >&2
    exit 75
  fi
  sleep 5
done
