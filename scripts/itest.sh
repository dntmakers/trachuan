#!/usr/bin/env bash
set -uo pipefail

tags=integration
if [ "${1:-}" = "-tags" ]; then tags=$2; shift 2; fi
[ $# -gt 0 ] || { echo "usage: scripts/itest.sh [-tags tags] <package|go test flag>..." >&2; exit 2; }

main=$(cd "$(git rev-parse --path-format=absolute --git-common-dir)/.." && pwd) || exit 2
[ -f "$main/.env" ] || { echo "itest: $main/.env not found" >&2; exit 2; }
unset HTTPS_PROXY https_proxy HTTP_PROXY http_proxy

# shellcheck disable=SC2016
exec "$(dirname "$0")/heavy-slot.sh" bash -c '
set -a; . "$0"; set +a
if [ -z "${PGPASSWORD:-}" ] && [ -n "${POSTGRES_PASSWORD:-}" ]; then export PGPASSWORD="$POSTGRES_PASSWORD"; fi
tags=$1; shift
GOMAXPROCS=4 exec go test -p 2 -tags "$tags" -count=1 "$@"' "$main/.env" "$tags" "$@"
