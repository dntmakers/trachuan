# Singapore source cache and reuse

For [Singapore collection](sg-collection.md). Start with fresh SSO HTML. Keep a
private local cache under `work/cache/sg/sso-v1/` on the MacBook. No cloud
account, bucket, remote manifest or archived download participates in
collection, comparison, recovery or fallback. Leave VN storage and existing
files elsewhere untouched. Keep the 76 private
[evaluation cases](sg-evaluation.md#old-product-roster) outside the source
cache. They never supply law, membership or validators.

## First collection and isolation

Initialize an empty production store and an empty production baseline set. The
first production run performs unconditional SSO reads for discovery, histories
and every selected edition. Require a complete verified 200 for each retained
resource. Disable conditional requests and cross-run reuse for that run even if
it spans several windows. Its own committed acquisitions survive restart. A
failed first collection cannot seed another production run. Enable production
baselines only after a complete, verified production fetch close.

Freeze the store and purpose in the run snapshot. Use `production/` for real
runs, `trials/<trial-id>/` for each approved measurement series and
`fixtures/<capture-id>/` for the recorder. Offline tests use isolated temporary
stores. Derive paths from validated internal IDs. Check ownership and private
permissions, reject links, path escapes and aliases, and never search parent or
sibling directories. Refuse a missing or inconsistent store binding on resume.

Partition workshop rows, acquisitions, baselines, content objects, artifacts,
checkpoints and derived caches by store. Never promote, link or copy a trial,
fixture or test result into production, even on an exact hash match. Only a
production run can supply a release. All live purposes share the same
[session lock and limiter](sg-collection.md#one-clock-and-lock), pauses and
[attempt accounting](sg-collection.md#window-close-and-attempt-accounting). A
store change cannot reset any traffic limit or clear an invalidation.

## Local objects and baselines

Redact HTML before hashing or persistence. Keep each retained body once per
store at `objects/<sha256>` using lowercase SHA-256 of its retained bytes. Keep
self-contained immutable workshop bundles for replay and checkpointing. Follow
[bundle stability](fetch-bundles.md#byte-stability). Bind the exact edition,
dates, outline and ordered resource inventory to each bundle. Store safe
requested and canonical URLs, page role, ordinal, retained length and hash. Pin
serialization, redaction and acquisition rules in the fetch recipe. Exclude
clocks, run IDs, validator headers, cache paths and attempt details from bundle
bytes. Equal retained content under the same recipe must yield the same manifest
and derived inputs on full and validated reads.

Like the [VBPL baseline](fetch-reuse.md#baseline), the SG workshop index names a
committed bundle and its producing run, item, generation and attempt. Key it by
store, country, source, edition key and fetch recipe hash. Freeze references
from the latest successfully closed eligible fetch at run start. A missing row
means a full read. Never infer a baseline from files alone. Stage candidate
references in the successful item transaction. Make them eligible together at
fetch close after control and integrity checks. Reject stale updates against a
newer committed baseline. A failed, incomplete or paused item or an adoption of
the same run's acquisition cannot advance the baseline.

Keep observation identity separate from content under the
[commit rules](fetch-bundles.md#observation-commit-and-recovery). Record a
retained 200 as a network observation with actual completion time. Bind the safe
validator and representation to the exact producing observation. For a verified
304 record adoption with the original body observation and time, plus the
current validation attempt and time separately. Keep the original link through
repeated validations. Never substitute filesystem time, HTTP `Date` or
validation time for a download. Only the independent attempt ledger accounts for
requests that produced no committed content.

## Same-run adoption

Apply [acquisitions](source-retry.md#acquisitions) before looking up a baseline.
For a replanned `expand` or `fetch` item check its own run, stage, key, frozen
selection, recipe, permission, invalidations, committed manifest hash and every
referenced bundle file. Adopt a verified acquisition with zero HTTP requests,
including zero conditional checks. Reproduce recorded gaps and resolve the item
normally. Write no new observations or baseline. Preserve the original
observation links. Recompute membership, relations and finalizer decisions on
rewind. A planned skip stays a skip.

A missing or corrupt acquisition is a logged miss. Read the frozen target in
full under normal admission. Replace the reference only on successful fenced
commit. A gap or failed attempt cannot supply an acquisition. Preserve the
[retry and rewind rules](source-retry.md#selection-and-rewind) and never use a
different edition when the target is unavailable.

## Fresh evidence in a new run

Read the catalogue and selected histories afresh in every new run. Check
permission, status, identity, version boundaries and the ordered outline. A
listing, issue date, URL or identical local hash cannot prove freshness. The
following conditional path applies only to later runs in the same store with an
eligible baseline. It never applies to discovery or expansion.

Unverified: On the PSA2019 Act, dated views, fragment and whole-body fixtures 11
to 14 and 23 and the SL views 18 and 19, record `ETag`, `Vary`,
`Content-Encoding`, `Cache-Control`, selected edition and body completeness.
Keep conditional reads off until reviewed source evidence and permitted paired
trials establish strong validator semantics for the exact route and variant.
Test unchanged bytes, changed wording, different editions and fragment changes.
A header alone proves no contract. Only fresh trial responses seed a trial.

1. Default to unconditional GET. Prefer one proven complete HTML body. Otherwise
   verify each required fragment separately. Require a full edition read on any
   change of edition, boundaries, outline, resource set or recipe. A navigation
   tag never covers linked pages.
2. Verify the entire candidate bundle and local objects, lengths, SHA-256s,
   identity, provenance and invalidation state. Match each requested URL and
   query, page or fragment identity, encoding and all `Vary` fields. Reject weak
   or absent tags, timestamps alone, `Vary: *`, session-dependent variants,
   forbidden storage and ambiguous evidence. On any miss read in full.
3. Send `If-None-Match` with the one verified strong ETag for that exact
   representation. Accept only a bodyless 304 with the same strong tag,
   consistent variant and cache policy, no redirect or challenge, and a second
   successful local verification. Count the request and actual transferred
   bytes. A complete validated 200 supplies fresh content. On changed content or
   tag, read every other resource of that edition unconditionally, including any
   already validated by 304. Never splice editions.
4. Reject unsolicited or inconsistent 304s and every other 3xx. Never follow a
   redirect. A contradiction invokes [invalidation](#full-fetch-controls). If
   local bytes disappear after a valid 304, discard the adoption and fetch the
   edition unconditionally once. Admit and account for every fallback and retry
   under [transport rules](sg-collection.md#transport-and-evidence). Never loop
   from a failed full read to another conditional request. If fresh evidence
   remains unavailable, withhold the edition and record a gap unless a pause,
   window close or infrastructure failure controls the outcome.

An identical full response can reuse local content and downstream artifacts. It
saves no transfer bytes. SSO never inherits the VBPL rule for serving an
unavailable source from its baseline.

## Full fetch controls

Before fetch freeze a deterministic sample of eligible editions under each
validator contract. Stratify by Act or SL, current or historical and whole or
fragmented. Order each nonempty stratum by SHA-256 of run identity and edition
key. Take the first and every hundredth thereafter. Cover every route class in
use. Include the cost within the approved attempt and byte limits.

For each control perform the ordinary conditional read and an independent
unconditional full read of the same edition and representation. Compare the
validator, ordered resources, identity, dates, headings and redacted content
hashes. Count both transfers. Never coalesce the control with another read. Hold
the item commit until the comparison passes. Store the result with the
acquisition so a verified same-run replay needs no repeat request.

A contradiction, including changed content under the same tag, disables that
validator contract across stores and runs. Record invalidation durably outside
the disposable cache. Block affected commits and publication, including work
already adopted under that contract. Identify dependents from validation
observations. Quarantine suspect entries, invalidate downstream decisions and
require fresh unconditional reads and a clean rebuild of affected outputs.
Preserve immutable evidence. Start a new run if a frozen acquisition is no
longer trustworthy. Re-enable only after review and new controls. Missing
controls, exhausted budgets or unresolved drift leave the proof incomplete.

## Concurrent work and recovery

Coalesce identical pending reads within one store, run, generation, stage and
frozen resource key. One producer owns the request and retry budget. Waiters
reuse the verified result or the same failure and link to the same attempt ID.
Deduplicate identical retained bytes within the store only. Never share pending
validations or request authority between runs.

Write to private temporary files. Verify length and SHA-256, sync and install
immutable objects atomically without overwriting existing bytes. Verify an
existing destination before reuse. Apply the
[terminal replay fence](pipeline.md#items-artifacts-and-gaps) first in the item
transaction. Recheck generation, attempt, store, source pause, invalidation and
baseline identity. Commit item, derived rows, observations, acquisition and
candidate reference together. Identical replay writes nothing. Conflicts roll
back. A crash before commit leaves no usable acquisition. Discard partial
transfers under the
[close rule](sg-collection.md#window-close-and-attempt-accounting).

Checkpoint references, observations, validation dependencies and invalidations
with the workshop. Retain complete referenced bundles separately from evictable
objects. Reconcile session state, attempt charges and later invalidations before
trusting a restored checkpoint. Missing proof disables reuse. An older
checkpoint cannot adopt a later orphan. Resume pending items in the same frozen
plan.

- On loss of a local object, restore it only from a verified committed bundle in
  the same store with matching provenance, size and digest. Otherwise make a
  full read. A missing cache directory requires explicit local reinitialization
  for the same store after checking the workshop binding. Never reset the
  ledger.
- On loss of the baseline index, run cold for cross-run reads. Retain verified
  same-run acquisitions. If a required committed artifact cannot be recovered
  through the normal checkpoint or replan path, stop that run and rebuild from
  fresh SSO reads in a new run. Never alter a published release.
- Treat unreadable storage, unsafe paths or failed writes as infrastructure
  errors. Stop before exceeding [disk limits](budgets.md#indexing). Measure
  object, workshop and checkpoint bytes separately. Evict only unreferenced
  objects after reconciling active runs, baselines and checkpoints.

## Downstream invalidation

Verify artifact manifests on every hit. Key each stage by its complete input
hash and frozen recipe. A changed body, outline, date, identity, resource
inventory or sanitization rule invalidates dependent extraction and version
evidence. Recompute relation targets on membership and evidence changes.
Recompute affected spans and chunks on text, context, boundary or recipe
changes. Reuse vectors only for exact model inputs and matching embedding
recipe, model, tokenizer and verified vector bytes. A changed corpus inventory,
provenance snapshot or indexing recipe requires a fresh build with corpus-wide
lexical statistics. Never reuse evaluation results across different builds,
fixtures or evaluation recipes. Apply
[rewind rules](source-retry.md#what-a-rewind-clears) before replanning.

## Evidence and tests

For each stage and cache mode report attempts, full 200s, valid and rejected
304s, same-run adoptions, misses by cause, coalesced waits, control reads,
interrupted repeats, wire bytes, retained bytes and local bytes read. Count
extraction, chunk and embedding hits, misses and model calls. Compare total warm
and incremental transfers including controls with matched clean reads. Show net
bytes and wall time saved or lost. Claim transfer savings only for fewer
measured bytes with equal output. Report zero conditional hits when no
trustworthy validator exists.

Test empty production startup beside populated fixture, trial and unrelated
stores. Require only fresh SSO reads and no cross-store writes. Verify shared
rate accounting, conflicting paths, complete cache loss, corrupt objects,
missing provenance, wrong editions, weak or reused tags, variant changes, stale
304s, lost bytes after validation, failed controls, changed fragments, parallel
duplicate requests, cancellation, crashes around commit and checkpoint rewind
after invalidation. Prove zero requests for verified same-run adoption. Change
one recipe or input at a time. Compare every mode with the
[clean reference](sg-collection.md#samples-and-acceptance).
