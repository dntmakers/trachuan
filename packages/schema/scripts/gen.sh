#!/usr/bin/env bash
set -Eeuo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$root"
mode="${1:-}"
if [ "$#" -gt 1 ] || { [ -n "$mode" ] && [ "$mode" != "--check" ]; }; then
  printf 'usage: gen.sh [--check]\n' >&2
  exit 2
fi
tmp="$(mktemp -d "$root/packages/schema/.schema-gen.XXXXXXXX")"
trap 'rm -rf "$tmp"' EXIT
cp packages/schema/openapi.yaml "$tmp/openapi.yaml"
if [ "$mode" = "--check" ]; then
  go run ./apps/server/cmd/schema-gen --check --file packages/schema/openapi.yaml
fi
go run ./apps/server/cmd/schema-gen --file "$tmp/openapi.yaml"
packages/schema/node_modules/.bin/openapi-typescript "$tmp/openapi.yaml" -o "$tmp/openapi.ts"
if [ "$mode" = "--check" ]; then
  if ! cmp -s packages/schema/openapi.yaml "$tmp/openapi.yaml" || ! cmp -s packages/schema/gen/openapi.ts "$tmp/openapi.ts"; then
    printf 'generated schema drifts; run make schema-gen\n' >&2
    exit 1
  fi
else
  cp "$tmp/openapi.yaml" packages/schema/openapi.yaml
  cp "$tmp/openapi.ts" packages/schema/gen/openapi.ts
fi
