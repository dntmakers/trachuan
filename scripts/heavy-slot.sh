#!/usr/bin/env bash
set -uo pipefail

[ $# -gt 0 ] || { echo "usage: scripts/heavy-slot.sh <command> [args...]" >&2; exit 2; }
[ -z "${TRACHUAN_HEAVY_SLOT:-}" ] || exec "$@"
command -v flock >/dev/null || { echo "heavy-slot: flock not found (brew install util-linux)" >&2; exit 2; }

dir=${TRACHUAN_LOCK_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/trachuan/locks}
queue="$dir/heavy-queue"
mkdir -p "$queue" 2>/dev/null || true
slots=${HEAVY_SLOTS:-2}
end=$((SECONDS + ${SLOT_WAIT:-5400}))
number=9223372036854775807
ticket=
exec 200>&- 201>&- 202>&- 203>&-

leave_queue() {
  [ -z "$ticket" ] || rm -f "$ticket"
  exec 202>&-
}

stop_when_late() {
  [ "$SECONDS" -ge "$end" ] || return 0
  leave_queue
  echo "heavy-slot: no free slot after ${SLOT_WAIT:-5400}s" >&2
  exit 75
}

join_queue() {
  local file name next=1
  { exec 201>"$queue/lock"; } 2>/dev/null || return 0
  until flock -w 5 -E 75 201; do
    [ $? -eq 75 ] || return 0
    stop_when_late
  done
  for file in "$queue"/[0-9]*; do
    name=${file##*/}
    case "$name" in *[!0-9]*) continue ;; esac
    [ "$name" -lt "$next" ] || next=$((10#$name + 1))
  done
  if { exec 202>"$queue/$next"; } 2>/dev/null && flock 202; then
    number=$next
    ticket="$queue/$next"
  fi
}

older_waiter_lives() {
  local file name
  for file in "$queue"/[0-9]*; do
    name=${file##*/}
    case "$name" in *[!0-9]*) continue ;; esac
    [ "$name" -lt "$number" ] || continue
    { flock -n -s -E 75 0 <"$file" 202>&-; } 2>/dev/null
    case $? in
      0) [ -z "$ticket" ] || rm -f "$file" ;;
      75) return 0 ;;
    esac
  done
  return 1
}

join_queue
exec 201>&-

while :; do
  pause=5
  if ! older_waiter_lives; then
    pause=1
    for ((i = 1; i <= slots; i++)); do
      lock="$dir/heavy$i.lock"
      [ -e "$lock" ] || : >"$lock" 2>/dev/null || true
      exec 200>&-
      exec 200<"$lock" || exit 66
      flock -n -E 75 200 202>&-
      rc=$?
      [ "$rc" -ne 75 ] || continue
      [ "$rc" -eq 0 ] || exit "$rc"
      leave_queue
      { (exec 2>&203 203>&-; export TRACHUAN_HEAVY_SLOT=$i; exec "$@"); } 203>&2 2>/dev/null
      exit $?
    done
  fi
  stop_when_late
  sleep "$pause" 202>&-
done
