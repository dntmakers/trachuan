#!/usr/bin/env bash
# Static checks before every push, including a Linux type check because CI runs on Linux. No tests, no network.
set -Eeuo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
bash scripts/check-lengths.sh
mapfile -t go_files < <(bash scripts/repo-files.sh '*.go')
if command -v gofmt >/dev/null && ((${#go_files[@]} > 0)); then
  unformatted=$(gofmt -l "${go_files[@]}")
  [[ -z "$unformatted" ]] || { echo "gofmt: $unformatted" >&2; exit 1; }
fi
command -v golangci-lint >/dev/null || { echo "Install golangci-lint before running pre-push" >&2; exit 1; }
for mod in $(bash scripts/repo-files.sh '**/go.mod' 'go.mod'); do
  dir=$(dirname "$mod")
  for target_os in linux darwin; do
    (cd "$dir" && export GOOS="$target_os" GOARCH=arm64 CGO_ENABLED=0 && golangci-lint run ./... && golangci-lint run --build-tags integration,faultinject,e2e,measurement,phapdien,livecheck ./... && golangci-lint run --build-tags frameworksproof ./... && golangci-lint run --build-tags integration,frameworksproof ./...)
  done
  (cd "$dir" && GOOS=linux go vet ./... && GOOS=linux go vet -tags integration ./... && GOOS=linux go vet -tags frameworksproof ./... && GOOS=linux go vet -tags integration,frameworksproof ./...)
done
if command -v npx >/dev/null && [[ -f package.json ]]; then
  npx prettier --check "**/*.md" "!**/AGENTS.md" "!**/CLAUDE.md" "!**/CLAUDE.local.md" "!instructions/**" "!docs/plans/**" "!.claude/**" "!**/node_modules/**" "!**/.venv/**"
  npx markdownlint-cli2 "**/*.md" "#**/node_modules" "#**/.venv" "#.superpowers" "#work" "#.playwright-mcp" "#**/test-results" "#**/playwright-report" "#**/AGENTS.md" "#**/CLAUDE.md" "#**/CLAUDE.local.md" "#instructions" "#docs/plans" "#.claude"
fi
if command -v uv >/dev/null; then
  (cd apps/docembed && uv run --frozen --only-group dev ruff check && uv run --frozen --only-group dev ruff format --check)
fi
if command -v shellcheck >/dev/null; then
  mapfile -t sh_files < <(bash scripts/repo-files.sh '*.sh' '.githooks/*')
  shellcheck "${sh_files[@]}"
fi
echo "pre-push: ok"
