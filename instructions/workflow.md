# Workflow

The primary session plans, writes documentation, edits and decides designs and ADRs, briefs, verifies and owns Git. A writer agent drafts designs and implements and troubleshoots bounded tasks, and a reviewer on a different model from the author reviews designs and code independently; the routes below name them. The primary asks the owner only for decisions the owner must make, one at a time, with a recommendation. It answers worker questions from the reviewed design, settles conflicts itself with the reviewer's input, and records approved contract changes in `docs/design/` or an ADR before work resumes.

## Routes

Use the first route that works, left to right. The owner prefers the GPT agents Sol and Terra for writing and code review, and Carbon for design review (2026-12-04). Antigravity's Claude and Gemini models have spare credits: run independent implementation slices on Antigravity Opus or Neon in parallel with Terra, each in its own worktree, and spread reviews of their work over Sol and Carbon (owner, 2026-12-17).

|Work|First|Fallback|Claude stand-in|
|-|-|-|-|
|Design, ADR or contract draft (role `designer`)|Astra|Sol|Opus|
|Design review (role `reviewer`)|Carbon|Sol|Fable|
|Implementation and troubleshooting (role `implementer`)|Terra; Astra for hard items the brief names; Antigravity Opus or Neon for parallel independent slices|Neon|Sonnet|
|Code review (role `reviewer`)|Sol|Carbon|Opus|
|Searches, summaries, mechanical reading|-|-|Claude `Explore` agent|

The primary writes documentation and prose itself, edits every design draft and decides. Role rules are in `instructions/roles.md`; each brief names the role and points the worker there.

Sol, Terra and Astra are GPT agents; Carbon, Neon and Antigravity Opus and Sonnet (`claude-opus-5-5`, `claude-sonnet-5-5` in `model_options`) are Antigravity models.

Dispatch with the project role agents in `.claude/agents/`: `implementer` (Terra), `reviewer` (Sol) and `designer` (Astra); each loads its role rules, so a brief holds only the task. For a hard implementation item use `subagent_type` `astra` and name the implementer role in the brief. For a Claude stand-in pass `model` `sonnet`, `opus` or `fable` to the same role agent; for Astra use `subagent_type` `astra` and name the role in the brief. Never use Luna. Terra, Sol and Astra are the owner's user-level agents; each alias resolves to the newest model of its family, so plans and briefs name the family, never a model ID. The worker's first report line is its runtime model ID, which must belong to the named family. When a user-level agent cannot be dispatched, use the Codex plugin (`codex:codex-rescue` agent for work, `/codex:review` or `/codex:adversarial-review` for review) with `--model` set to the newest ID of the family in `~/.codex/models_cache.json`.

Antigravity runs through the duolane bridge (`mcp__plugin_duolane_agy__*`, available while `duolane agy serve` runs). Model IDs come from `model_options` of `agy_create_session`, never from memory; Neon and Carbon are the newest IDs of those names. A writer turn is `agy_send_message` with the Neon or Antigravity Opus ID and `effort` `high` (the bridge lowers an unoffered level, never raises it): it can edit files and its session opens in the main checkout, so the brief names the worktree by absolute path and forbids Git state changes and credential files, and the turn asks for the final report only, at most 60 lines. Use one session per worker and continue it in the same session, passing the model again on each turn. The primary sends writer and review turns itself: the plugin's hook wakes the main conversation when a task started with `agy_send_message` or `agy_send_review` ends, with its task ID and status, and the primary then reads the result once with `agy_get_status`; never poll. A subagent gets no such wake-up and must wait with `agy_get_status` and `wait_secs`. A `quota_exhausted` failure or a quota notice is not a result: never retry it automatically; take the next route. A review turn is `agy_send_review` with the Carbon ID, or the `duolane:agy-reviewer` agent with the model named in the brief; a review turn is not a sandbox, so the brief still forbids edits. A review turn reads only files inside its workspace, the main checkout, and runs no commands: put the brief, the diff and the full text of each changed file in one bundle under the gitignored `work/review/` of the main checkout, tell the reviewer the checkout itself is the state before the change, name the bundle in the prompt, and delete it after the review.

Licensed framework material may go to every coding agent, Antigravity included (owner, 2026-12-14): [frameworks access](../docs/design/frameworks-access.md#licensed-material-and-where-it-may-be) lists the places and the approved uses.

When a route is down or a turn fails twice, take the next column: Neon when the GPT writer fails, Carbon when Sol fails or wrote the change, Sol when the bridge or Carbon fails and Astra wrote the change. When neither works, use the Claude stand-in with the `Agent` `model` `sonnet`, `opus` or `fable`. Never fork for independent review: a fork inherits the parent model and context.

A reviewer never runs on the author's model. Carbon and Fable never write code; Astra writes code only for hard items the primary names (owner). Every worker has every tool, so a reviewer brief forbids edits, writing commands and Git. Give reviewers the exact diff, worktree status, local checks and exact-commit CI evidence. Resume the same reviewer to confirm fixes, and answer a worker's question in the same agent or session instead of starting a fresh one.

## Flow

1. Read the design and accepted ADRs for the area. An accepted ADR wins over design text; design wins over a plan.
2. For a contract or architecture change, the designer drafts the proposal from the primary's brief, the primary edits and decides, and the design reviewer reviews it before any code. Documentation and prose the primary wrote need no independent review. Small changes skip design.
3. Brief one implementer per bounded task with exact owned paths. Failing test first, then the smallest fix. Adversarial cases for hostile input, authorization, races and bounds belong to the author.
4. The primary runs `make pre-push` and the checks the brief names, inspects the diff and report, then dispatches the independent reviewer once after the last code task. One-line and test-only changes skip review.
5. Return findings to the author; the same reviewer confirms the fixes.
6. Push a branch, open a draft pull request, mark it ready when complete. Landing needs independent review and green CI on the exact head; the primary then merges (feature PRs without `--admin`) and deletes the branch. A change only to agent setup or working process (`.claude/`, AGENTS.md, CLAUDE.md, `instructions/`) needs no independent review: the primary merges it after `make pre-push` with `gh pr merge --admin`, which the repository admin role may bypass on the `main` ruleset.
7. When CI fails, the primary saves the failing job logs to the scratchpad and briefs `implementer` with them. Two red runs from the same cause means stop and repair the process.

## Reviews

Security-relevant work beyond one line needs an adversarial pass before merge: login, sessions, OAuth, tokens, CIMD fetching, rate limits, corpus release activation, backups, deploy and release workflows. Model these attackers: an anonymous visitor; a signed-in user attacking another account; a hostile MCP client or CIMD document; a stolen token or cookie; a network position between client and edge; a compromised container on the host; a leaked backup.

A corpus fix for a defect that a person or an outside report found and no detector opened merges only when a detector for its class exists, in that pull request or an earlier one, or when the pull request body says in one line why the class cannot be seen in data (`docs/design/knowledge-loop.md` "From finding to knowledge"); reviewers check it.

Review output: Verdict (`merge`, `fix first`, `redesign`); Findings ordered blocker, major, minor as `R-nn. [severity] [category] file:line` for code, `S-nn.` for design, `A-nn. [attacker]` for adversarial; Checks read; Not checked. Quote the text, state the failure scenario, give one fix sentence. Do not write the fix.

## Briefs and reports

Follow AGENTS.md "Briefs and reports". Give a GPT implementer one or two concrete items per brief, each with its failing test and check command, then continue the same agent with SendMessage for the next; review briefs may stay whole. If Terra stops once without progress on a multi-step feature, move the step list to Neon. Keep briefs in the scratchpad and point at exact files. Workers send no progress messages and write no report files: the final message is the report. A worker may refuse a scope expansion sent by SendMessage; then start a fresh agent with the expanded brief. Workers take heavy checks through `scripts/heavy-slot.sh` and PostgreSQL tests through `scripts/itest.sh`, at most two heavy jobs at once across all sessions. Workers report an edit needed outside their paths instead of making it. Never hand-edit generated output; regenerate from the source and report every generated file changed.
