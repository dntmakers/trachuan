# AGENTS.md

## Scope and authority

This file owns the shared rules for Claude Code and Codex in trachuan. `CLAUDE.md` imports it and adds Claude Code specifics. Component `AGENTS.md` files, added when a component exists, map local sources, boundaries and checks. Worker role rules are in `instructions/roles.md`.

Direct owner instructions and platform safety rules come first.

## What trachuan is

A citable corpus of Vietnamese law served to AI agents over MCP and to people through a website, where reading the full text needs an account. Evidence only: no answer model, generative model or reranker runs on our servers; the query embedder is the only served model. Vietnam first; country, keys and routes carry a country code from day one. Successor to banhmi (archived); it reuses banhmi's data, never its code. Design: `docs/design/README.md` and `docs/adr/`.

Language: documents, code, comments and commits in English. Product interface in Vietnamese with optional English. Legal text is never translated.

## Map

|Question|Entry point|
|-|-|
|What should the system become?|`docs/design/README.md` and accepted ADRs in `docs/adr/`|
|Why was a choice made?|`docs/adr/` (one topic per file, with History)|
|What exists now?|Code, deployment configuration, `docs/architecture.md`|
|How is production operated?|`docs/runbooks/`|
|What work remains?|`docs/plans/`|
|How should documents read?|`docs/standards/engineering.md`|
|Where is old evidence?|`docs/research/`|

|Doing|Read first|
|-|-|
|Planning, briefing, implementing, reviewing|`instructions/workflow.md`|
|Dispatching a worker|`.claude/agents/` role agents (`implementer`, `reviewer`, `designer`)|
|Go or SQL|`instructions/go.md`|
|Python (`apps/docembed`)|`instructions/python.md`|
|Nuxt or TypeScript|`instructions/web.md`|
|Containers, host, OpenTofu, releases|`instructions/deploy.md`|
|Tests, evaluation, CI evidence|`instructions/testing.md`|

Precedence: an accepted ADR wins over design text; design wins over a plan. Code, deployment configuration and the OpenAPI document must agree about implemented behavior; a disagreement is a defect to repair together.

## Agents

The primary session owns documentation, design and ADR decisions, briefs, verification, Git, tags and deploys. A writer model drafts designs and implements, and a reviewer on a different model reviews designs and code; `instructions/workflow.md` owns the routes (Claude models design and write, Gemini Carbon reviews, both through Antigravity first; Claude Code's own models are the fallback), dispatch and fallbacks. No model reviews its own work.

|Lane|Owned paths|Never|
|-|-|-|
|backend|`apps/server/`, `apps/corpus/`, `apps/docembed/`, root `internal/`, `packages/schema/`, migrations|Edits web UI or production infrastructure|
|frontend|`apps/web/`|Edits Go, migrations or infrastructure|
|devops|`deploy/`, `.github/workflows/`, release scripts|Reads secret values or applies infrastructure unreviewed|

## How we work

- Small releases, one change per patch tag. GitHub CI is the gate; a tag and a deploy need green CI on that exact commit.
- Write the failing test first, then the smallest correct change. Follow nearby code; do not add features, refactors or files beyond the brief.
- Keep files small: Markdown at most 300 lines (plans in `docs/plans/` exempt), non-test code at most 400 (`scripts/check-lengths.sh`, enforced in the pre-commit hook). Split by concern, one concern per file, named after it.
- Each fact has one home. Plans are deleted when done; design, ADRs, code and runbooks remain.
- Upgrade outdated tools on the Mac. If an installed tool is newer than the repository pin, raise the pin, update affected build recipes and verify the outputs. Never downgrade or hold a tool to match an older pin. Ask the owner before switching language release lines.
- Never commit secrets, personal data or user questions. The repository may become public.
- Plain words, active voice, no em dashes, no plan or task IDs in code or living docs. Agent-only files (this file, `instructions/`, `.claude/`, `docs/plans/`) stay minified: one line per paragraph or list item.

## Briefs and reports

A brief names the objective, authorities to read, owned paths, forbidden actions, definition of done, checks the primary will run, and the report contract. Implementers and reviewers start with `git status --short`. Leave existing changes alone. Stop at a document conflict, overlapping ownership or missing decision; report it instead of inventing a contract.

A report lists exact new, changed and deleted files; checks run with results; checks not run with the command and reason; evidence paths; open items. The worker's final message is the complete report.

## Git

Only the primary changes Git state. Workers read status and diffs; they never add, commit, stash, reset, switch branches or create worktrees.
