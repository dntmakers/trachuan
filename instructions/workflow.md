# Workflow

The primary session plans, writes documentation, edits and decides designs and ADRs, briefs, verifies and owns Git. A writer agent drafts designs and implements and troubleshoots bounded tasks, and a reviewer on a different model from the author reviews designs and code independently; the routes below name them. The primary asks the owner only for decisions the owner must make, one at a time, with a recommendation. It answers worker questions from the reviewed design, settles conflicts itself with the reviewer's input, and records approved contract changes in `docs/design/` or an ADR before work resumes.

## Routes

No model family is bound to a role (owner, 2026-12-27). The owner may name Claude, Gemini or GPT for any design, implementation or review; that choice holds for the work or the session it was given for. When the owner names none, use Claude models for everything, reviews included. For Claude models spend the Antigravity quota first and use Claude Code's own models when Antigravity is out of quota, down, or cannot do the task (owner, 2026-12-27). The table is the default. Use the first route that works, left to right.

|Work|First|Fallback|
|-|-|-|
|Design, ADR or contract draft (role `designer`)|Antigravity Opus|Claude Code Opus, then Sonnet|
|Design review (role `reviewer`)|Antigravity Opus for work by Sonnet; Fable for work by Opus|another Claude model that is not the author|
|Implementation and troubleshooting (role `implementer`)|Antigravity Sonnet; Antigravity Opus for hard items the brief names|the same model in Claude Code, then the other of the two|
|Code review (role `reviewer`)|Antigravity Opus for work by Sonnet; Fable for work by Opus|another Claude model that is not the author|
|Searches, summaries, mechanical reading|Antigravity Sonnet|Claude `Explore` agent|

The primary writes documentation and prose itself, edits every design draft and decides. Role rules are in `instructions/roles.md`; each brief names the role and points the worker there.

Antigravity writers: one session per task from `agy_create_session`, turns through `agy_send_message` with the model ID from `model_options`, passed again on every turn. The session loads no role file, so the brief starts with the role: read AGENTS.md, `instructions/roles.md` and the language file, and names the worktree by absolute path, because the session opens in the main checkout. The brief forbids Git state changes and edits outside the owned paths; the primary checks `git status` of the worktree and of the main checkout after each turn. The bridge may run commands without asking, so never give a writer a task that needs production access or secret values. Fixes and questions go to the same session.

Dispatch Claude Code workers with the project role agents in `.claude/agents/`: `designer` (Opus), `implementer` (Sonnet) and `reviewer` (Fable); each loads its role rules, so a brief holds only the task. Pass `model` `opus` to `implementer` for a hard item. Run independent slices in parallel, each in its own worktree. Plans and briefs name the model family, never a model ID. The worker's first report line is its runtime model ID, which must belong to the named family.

Every Antigravity review runs through the duolane bridge (`mcp__plugin_duolane_agy__*`, available while `duolane agy serve` runs). Take the newest ID of the chosen model from `model_options` of `agy_create_session`, never from memory. A review turn is `agy_send_review` with that ID, or the `duolane:agy-reviewer` agent with the model named in the brief; continue in the same session to confirm fixes, passing the model again on each turn. The primary sends review turns itself: the plugin's hook wakes the main conversation when the task ends, with its task ID and status, and the primary then reads the result once with `agy_get_status`; never poll. The first status read returns every event, so read only its `result`. A subagent gets no such wake-up and must wait with `agy_get_status` and `wait_secs`. A `quota_exhausted` failure or a quota notice is not a result: never retry it automatically; take the next route. A review turn is not a sandbox, so the brief forbids edits. It reads only files inside its workspace, the main checkout, and runs no commands: put the brief, the diff, the check output and the full text of each changed file in one bundle under the gitignored `work/review/` of the main checkout, tell the reviewer the checkout itself is the state before the change, name the bundle in the prompt, and delete it after the review.

Licensed framework material may go to every coding agent, Antigravity included (owner, 2026-12-14): [frameworks access](../docs/design/frameworks-access.md#licensed-material-and-where-it-may-be) lists the places and the approved uses.

Proxy: a session started through duolane has `HTTPS_PROXY` set; check with `[ -n "${HTTPS_PROXY:-${https_proxy:-}}" ]`. Only then unset the proxy variables for subprocesses that reach the network or localhost. In any other session add no proxy handling to commands or briefs.

When a route is down or a turn fails twice, take the next column. Never fork for independent review: a fork inherits the parent model and context. A reviewer never runs on the author's model. The same model on both routes counts as one model. Every worker has every tool, so a reviewer brief forbids edits, writing commands and Git. Give reviewers the exact diff, worktree status, local checks and exact-commit CI evidence. Resume the same reviewer to confirm fixes, and answer a worker's question in the same agent or session instead of starting a fresh one.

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

Follow AGENTS.md "Briefs and reports". Give an implementer one reviewable slice per brief, each item with its failing test and check command, then continue the same agent with SendMessage for the next; for a large slice ask for a plan first. Keep briefs in the scratchpad and point at exact files. Workers send no progress messages and write no report files: the final message is the report. A worker may refuse a scope expansion sent by SendMessage; then start a fresh agent with the expanded brief. Workers take heavy checks through `scripts/heavy-slot.sh` and PostgreSQL tests through `scripts/itest.sh`, at most two heavy jobs at once across all sessions. Workers report an edit needed outside their paths instead of making it. Never hand-edit generated output; regenerate from the source and report every generated file changed.
