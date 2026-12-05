#!/usr/bin/env bash
set -Eeuo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/packages/schema/scripts" "$tmp/packages/schema/gen" "$tmp/packages/schema/node_modules/.bin" "$tmp/bin"
cp "$root/packages/schema/scripts/gen.sh" "$tmp/packages/schema/scripts/gen.sh"
printf 'original yaml\n' > "$tmp/packages/schema/openapi.yaml"
agext="$tmp/packages/schema/gen/openapi.ts"
printf 'original typescript\n' > "$agext"
cat > "$tmp/bin/go" <<'EOF'
#!/usr/bin/env bash
set -eu
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--file" ]; then printf 'generated yaml\n' > "$2"; exit 0; fi
  shift
done
exit 2
EOF
cat > "$tmp/packages/schema/node_modules/.bin/openapi-typescript" <<'EOF'
#!/usr/bin/env bash
set -eu
[ "$(<"$1")" = 'generated yaml' ] || exit 3
exit 42
EOF
chmod +x "$tmp/bin/go" "$tmp/packages/schema/node_modules/.bin/openapi-typescript"
set +e
PATH="$tmp/bin:$PATH" bash "$tmp/packages/schema/scripts/gen.sh"
status=$?
set -e
[ "$status" -eq 42 ]
[ "$(<"$tmp/packages/schema/openapi.yaml")" = 'original yaml' ]
[ "$(<"$agext")" = 'original typescript' ]
