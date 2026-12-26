@AGENTS.md

## Claude Code specifics

- The primary session runs Claude Code's default prompt with this file and `CLAUDE.local.md`; the owner picks its model with `/model`. Duties are in AGENTS.md "Agents" and `instructions/workflow.md`.
- Agent dispatch, model routes and fallbacks are in `instructions/workflow.md`; worker role rules in `instructions/roles.md`.
- When a worker stops with a question, answer it with SendMessage to the same agent instead of starting a fresh one. Put standing answers for small ambiguities in the brief.
- Write briefs with a quoted heredoc (`<<'EOF'`); point workers at exact files, not whole dependencies.
- Probe and fixture-recording scripts record what the source returns and stop only on real errors (transport failure, non-2xx), never on valid but unexpected shapes such as nullable fields or an HTTP 200 with an error envelope.
- When a reviewer keeps finding variants of one edge case, close the class with one fail-closed rule in the design and enforce it in one function; collapse parallel code paths rather than patching each.
- Low-risk slices (read-only paths, decode fixes, docs) get one review round, and low findings are fixed without a separate confirmation; writes, security and release paths keep the full process.
- Keep briefs, reports and temporary source files in the scratchpad, outside the checkout. Go tools can scan `.go` files under gitignored `work/`. Fix every finding inside the slice's scope before merge, including Go-versus-Python parity gaps in the same validator; only a finding outside the scope, or blocked by a missing decision, missing access or a separate rollout, becomes a line in `docs/plans/backlog.md` that names which.
- Capture a check's exit status before filtering its log; `make pre-push | tail -1` can hide a failure.
- Run `make pre-push` before every push and the checks the brief names from `instructions/testing.md` on this MacBook. Run long jobs with `run_in_background`.
- Local PostgreSQL (`127.0.0.1:25433`) and Temporal (`127.0.0.1:27233`) run only while a task needs them: start with `make services-up` (or `make db-up`), and run `make services-down` when the task ends. Before stopping, check that no other session uses them: `ps -axo command` shows no `postgres: <role> <database>` client backend and no running `*.test`, `scripts/itest.sh` or corpus run. Their data stays on disk.

## Gotchas

- The Bash tool runs zsh: `$var` does not word-split (use `${=var}`); `"$sha:refs/heads/main"` is a history modifier and `"$m[1m]"` a subscript, write `"${sha}:refs/heads/main"` and `"${m}[1m]"`.
- GNU tools come first on PATH: `sed -i`, not `sed -i ''`. Use `/usr/bin/grep` when `grep` is aliased to ugrep and a pattern fails with a complexity error.
- `gh` holds several accounts; for repository writes use `GH_TOKEN=$(gh auth token -u dannyota)`, and push with `git -c credential.helper= -c 'credential.helper=!gh auth git-credential' push`, since the default helper answers as another account (403).
- Integration tests in a worktree: `scripts/itest.sh [-tags t] <packages> [go test flags]` from the worktree root; it loads the main checkout's `.env` (no link needed) and waits for a heavy slot. `make test-integration` still needs `ln -s /Users/danny/src/dntmakers/trachuan/.env .env` (worktrees live under `../trachuan-worktrees/`, where a relative `../trachuan/.env` dangles); remove the link after.
- Edited Markdown under `docs/` (not plans) must pass Prettier before `make pre-push`: `make docs-fmt`, or for a worktree file `npx --no-install prettier --write <absolute path>` run from `apps/web` of the main checkout, since worktrees have no `node_modules`.
- For a reviewer diff that includes new files: `git add -N . && git diff > <scratchpad>/x.diff`.
- OCR private-path checks need ACLs, which only Darwin inspects, so Ubuntu CI fails tests that touch private paths without `requireOCRFS`. Before pushing changes to `internal/frameworks/`, run the tests on Linux: `m=$(go env GOMODCACHE); podman run --pull=never --rm -e GOPROXY=off -v "$PWD":/src -v "$m":/go/pkg/mod:ro -w /src docker.io/library/golang:1.27 go test ./internal/frameworks/... ./apps/corpus/internal/cli`.
- `deploy/host/deploy-policy.json` and its embedded copy `internal/releaseverify/deploy-policy.json` stay byte-identical; change both in one commit.
- `gh pr merge` can answer 502 after the merge happened; read `gh pr view <n> --json state` before retrying.
- Heavy jobs: at most two at once across all sessions. Wrap each (`make pre-push`, integration tests, proofs, web Playwright runs, Linux podman runs) in `scripts/heavy-slot.sh`, which takes one of two shared flock slots under `~/.cache/trachuan/locks` (`SLOT_WAIT` seconds, exit 75 on timeout). Waiters run in arrival order, also across different `HEAVY_SLOTS` values; a stopped (SIGSTOP) waiter blocks those behind it, and a worktree with an older copy of the script does not queue and can overtake. Nesting is safe: a command already inside a slot (`scripts/itest.sh` takes one) runs without a second lock. `make pre-push` also waits while `pgrep -x golangci-lint` prints anything; lint exit 3 means a parallel run. Integration fixtures use unique per-run role and database names so parallel runs never collide.
- A safety check blocks `rm` on `$S/...` globs; write `"${S:?}"/file` or the literal path.
- Never print raw OCI log or audit records; they can carry short-lived tokens. Query metrics, or select named fields.
