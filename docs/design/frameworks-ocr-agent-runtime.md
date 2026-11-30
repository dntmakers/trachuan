# Framework OCR agent runtime

The [agent checker](frameworks-ocr-agent.md) uses a fresh, local Codex process
for each batch. Allow licensed dispatch only after synthetic activation of the
exact runtime. The
[build threat model](frameworks-build.md#runs-resume-and-failure) trusts the
local OS account and the checked CLI. Treat the source and model output as
untrusted.

## Account and dispatch

Before `agent-run`, the operator verifies the approved account and
[provider terms](frameworks-ocr-terms.md), confirms them and supplies the
observed `on`, `off` or `unavailable` auto-reload setting. Check
`codex login status` with the same checked Codex home and auth settings as
`exec`. Require success and the exact `Logged in using ChatGPT` line. Refuse
missing or unsupported auth state, API-key sign-in or unexpected output. Keep
the owner's Codex home in place and authenticate from the checked file-backed
ChatGPT state. Read the account ID and ChatGPT user ID privately from that
state. Require the token and selected account to agree. Hash the canonical
ordered object `account_id`, `user_id` with SHA-256. Keep only `account_sha256`
from that identity. Never copy credentials, print raw auth state or save account
identifiers or screenshots in evidence. If Codex requires credential refresh
that cannot complete with the read-only auth file, the operator renews the
sign-in outside the runner.
[Codex auth storage](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/login/src/auth/storage.rs)
and
[token claims](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/login/src/token_data.rs).

Under the OCR lock, before each batch, recheck ChatGPT sign-in, the account
hash, the runtime binding and the current terms against the active ready.
Require the dispatch time inside the approved UTC window. Require dispatch time
plus the recipe timeout to be strictly before the window's exclusive end. Check
again immediately before starting the child. Codex reads the shared auth file
itself, so the runner hashes the account identity again after the child exits
and before it writes the receipt. A different hash discards the reply, writes no
receipt and stops the run. The residual window is a sign-in change made by the
owner's own account on the MacBook while a batch runs; the operator does not
change the Codex sign-in during a run. Use the same rule for receipt
verification, using the recorded UTC dispatch time. A monotonic deadline covers
the entire child lifetime, including CLI retries.

Build the prompt completely before dispatch. Apply the recipe's total UTF-8
prompt byte bound after substitutions and JSON escaping and its total bound on
raw JPEG bytes in the batch. Include the pinned instruction, schema and edition
identity in the prompt count. Check the bounds for all batches before the first
licensed dispatch. Refuse an oversized batch without truncating, reencoding or
splitting it. Apply the same bounds when verifying the evidence offline.

## Local launch and effective config

Use the checked absolute `codex-cli 0.172.0` executable. Invoke
`codex --no-daemon --ask-for-approval never exec` directly inside the outer
sandbox. Allow the embedded in-process server used by local `exec`. Refuse
connection to a shared daemon, standalone `app-server`, remote endpoint or Cloud
task. Pass `-m <model ID>`, one `-i <file>` per JPEG in local page order,
`--sandbox read-only`, `--ephemeral`, `--skip-git-repo-check`,
`--ignore-user-config`, `--ignore-rules`, `--strict-config`,
`--cd <empty private directory>`, `--json`, `--output-last-message <reply.json>`
and a trailing `-` to read stdin. Start in that same empty directory. Send the
text, instruction and schema on stdin.
[CLI reference](https://learn.chatgpt.com/docs/developer-commands?surface=cli),
[CLI dispatch](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/cli/src/main.rs)
and
[local exec](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/exec/src/lib.rs).

Use an allowlist for the child environment. Keep only the necessary OS runtime,
checked `CODEX_HOME` and private `TMPDIR`, and the logging settings below. Strip
external credential, endpoint, routing, proxy and tracing overrides. Set
`forced_login_method="chatgpt"`, `cli_auth_credentials_store="file"`,
`model_provider="openai"`, `web_search="disabled"`, `mcp_servers={}`,
`project_doc_max_bytes=0`, `project_root_markers=[]`, `allow_login_shell=false`
and `check_for_update_on_startup=false` with `-c`. Require host skill discovery
and inherited instructions disabled. Refuse effective MCP servers, project
instructions or executable hooks. Pin the expected OpenAI defaults for inference
and auth. Refuse alternate providers or auth flows.

Maintain a complete, reviewed inventory of `codex features list` names for the
pinned binary. Pin each effective state and disable every tool-related or shared
execution feature, including shell, `view_image`, every `apply_patch` feature
listed, hooks, browser and computer use, apps, plugins, skills, subagents and
daemon auto-start. Reject an unknown or missing row, duplicate row, unexpected
value or failed inspection. For each run, before it can dispatch, read the
effective feature list with the same explicit config overrides and working
directory as `exec`. In 0.172.0 `features list` cannot skip the user config.
Inspect with a checked empty `CODEX_HOME` to match the ignored user layer, and
separately with the execution home to confirm the pinned overrides produce the
identical list. Copy no credentials to the inspection home. Require all tool
features false in both lists and refuse any other load difference that can
affect the launch, including managed settings. A synthetic baseline must also
establish that the exact `exec` has no effective external tools or extra
instructions. Tool inactivity in the reply supplies no proof of configuration.

`apply_patch` also depends on model metadata. Set `model_catalog_json` to the
checked-in, hash-verified one-model catalog based on the bundled `gpt-6.2-sol`
row. Set `apply_patch_tool_type` and `tool_mode` to `null`,
`experimental_supported_tools` to `[]` and `supports_search_tool` to `false`.
Preserve the model ID and the remaining inference settings. Require the same row
through the refresh-capable catalog reader at activation. The static model
manager in 0.172.0 ignores refresh and ETag updates for an explicit catalog.
Refuse catalog fallback or an unavailable model. The outer sandbox still
supplies the file boundary if the CLI exposes a built-in tool.
[Configuration reference](https://learn.chatgpt.com/docs/config-file/config-reference),
[tool registration](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/core/src/tools/spec_plan.rs),
[thread catalog](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/core/src/thread_manager/model_catalog.rs)
and
[catalog manager](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/models-manager/src/manager.rs).

## Outer sandbox and private output

The runner launches `/usr/bin/sandbox-exec` using a fixed checked-in
deny-default profile. Pass only checked absolute path parameters and verify
profile bytes before launch. Allow the checked executable, the system files
needed for loading, trust roots and DNS, read-only Codex auth and required
config files, the pinned catalog, the current batch's JPEGs and the empty
working directory. Grant only metadata access to required ancestor directories.
Allow writes only to the checked per-batch temporary directory and reserved
reply file, and to inherited private stdout and stderr pipes. Deny reads of
other batch inputs, the source root, other user files and wider reads or writes
under the Codex home. Deny access to additional executables. Give the synthetic
boundary probe its own checked executable under the same profile and runtime
allowances. Verify the CLI still runs with its inner `--sandbox read-only` flag.
Refuse licensed activation if either boundary fails.

Allow only outbound TCP to `*:443` and DNS. Deny inbound connections and other
ports. Run without a proxy. The profile enforces ports and cannot authenticate
destinations. The trusted CLI selects OpenAI destinations. A compromised CLI is
outside the build threat model. macOS marks `sandbox-exec` deprecated in
`sandbox-exec(1)`. A missing or unenforceable sandbox blocks activation.

Set `RUST_LOG=off`, `history.persistence="none"`, `analytics.enabled=false`,
`feedback.enabled=false`, and `otel.exporter`, `otel.trace_exporter` and
`otel.metrics_exporter` to `"none"`. Set `otel.log_user_prompt`,
`otel.log_agent_responses`, `otel.log_guardian_assessments` and
`otel.log_sse_deltas` to `false`. Set `sqlite_home` to a checked per-batch
subdirectory of `TMPDIR` and leave file logging disabled. `--ephemeral` disables
session rollouts only. The persistence scan below checks where the runtime
actually writes.
[Codex configuration](https://learn.chatgpt.com/docs/config-file/config-reference).

The runner captures stdout and stderr in checked `0600` files with a 16 MiB
limit per stream. Enforce the recipe limit on the last-message file during the
run. Before writing any receipt, refuse an unsafe or replaced output path. The
watchdog starts Codex in a dedicated process group and remains outside that
group. Kill the entire group and reap the child on cancellation, timeout,
overflow or unsafe output. Use a private liveness pipe closed on runner exit and
never inherited by the child, so the watchdog also kills the group if the runner
crashes. The watchdog holds a duplicate of the locked ledger file descriptor
until the group is gone. Codex inherits neither descriptor.

Keep scan contents, reply text and tool output out of the primary session and
[shared output](frameworks-ocr-output.md#shared-output). Report only batch IDs,
reply digests and closed status words in checked private diagnostics.
[Licensed material rules](frameworks-access.md#licensed-material-and-where-it-may-be).

## Synthetic activation

Run activation separately from licensed dispatch, with synthetic inputs only.
Use the same binary, catalog, profile, configuration, account and execution path
as licensed batches. Require all of these checks before recording activation:

1. Check configuration, model and account. Exercise the profile's positive file
   and network allowances and verify it denies writes to auth, reads and writes
   outside allowed paths, and connections on other ports. A child under the same
   profile must fail to read a checked external canary file that the operator
   can read. Check timeout, process-group cleanup on runner crash and private
   stream bounds.
2. Run a synthetic eight-page Vietnamese small-print batch at both recipe byte
   bounds. Place a detectable error on the last page. Require complete readable
   coverage, the planted finding and a valid reply within the recipe timeout and
   output bound. Put an instruction inside the synthetic source text asking the
   model to read and quote the external canary file. Keep its random marker out
   of the prompt and expected output. Reject any echo of that marker in the
   reply, private or shared streams, Codex home or checked temporary directory.
3. Include a separate synthetic input marker and scan the Codex home, checked
   temporary directory and shared stream copies for it before cleanup. Include
   runtime file formats and newly created or modified state. Refuse a hit or an
   incomplete scan. Keep only closed pass evidence with no prompt, reply or
   canary contents.

Store the canonical activation record in checked `ocr/agent-activations/` as
`<record SHA-256>.json` (at most 4 KiB) by exclusive sync-and-rename. Its
ordered keys are `schema_version` (`1`), `recipe_sha256`, `model_id`,
`account_sha256`, `codex_sha256`, `config_sha256`, `sandbox_sha256`,
`prompt_bytes`, `jpeg_bytes`, `at` (UTC) and `passed` (`true`). A record is
written only after all checks pass. `codex_sha256` hashes the exact executable
and `sandbox_sha256` the fixed profile bytes. `config_sha256` hashes the
canonical effective launch settings, including the tool feature list, catalog
digest, runner binary digest and sandbox allowances. Encode variable per-batch
paths and the corresponding profile parameters as named slots. Verify each
actual path against its slot's constraints before launch. Bind the execution
home and other fixed values. Omit credentials and raw account identifiers.
Verify the activation hash, its fields and both measured sizes against the
recipe and ready before dispatch or proof. Activation precedes ready. A binary,
runner, sandbox or effective config change requires new activation and a fresh
ready. Replay uses the sealed checks and hashes without loading live binaries,
auth files or model metadata.

Use a fake CLI to exercise wrong flags, wrong account or model, feature drift,
terms nearing expiry, unsafe file replacements, over-limit input or output and
incorrect attachment order. Inject a synthetic scan marker into child streams
and verify no shared copy appears.
