# Text component membership

Proposed run-admission rule for [text components](text-components.md). A
registry entry selects an appendix for review; it never grants corpus
membership. Use the existing [presence rule](scope-adoption.md#presence),
independently of stored fetch artifacts and
[body-source selection](text-component-admission.md#selected-and-emitted-body-sources).

## Trusted inventory

For frozen selection version 1, read verified `run_scope.final_snapshot`,
`final_hash`, `fetch_close_input_hash` and the complete current-run fetch-item
inventory in one consistent, generation-fenced read under the existing run lock.
Require committed fetch finalization. Verify canonical final bytes/hash and the
[fetch-close input hash](source-execution.md#fetch-close-finalization),
including every fetch key, state and artifact digest against its frozen
seeds/expanded phase. Neither mutable `run_document` rows nor a retained
artifact chooses membership. Missing or mismatched phase, close hash or
source-list version fails; never fall back to legacy or to every done fetch.

Use the frozen source list to dispatch selection version 0 explicitly. Apply the
[legacy inventory and presence rules](scope-adoption.md#inventory): expected
keys from its current-run inventory, excluding keys with `withdrawn` or
`scope_removed` gaps. Read keys, fetch states, artifact identities and exclusion
gaps consistently. A nil active-key view is the declared legacy mode only, not
proof that a version-1 phase is optional. Historical legacy and
`detector-inputs/1` runs keep their original bytes, hashes and interpretation;
this compatibility rule concerns opt-in component runs on selection version 0.

Validate the frozen registry and the entire committed fetch inventory before
filtering. Reject duplicate keys, malformed done bindings, wrong artifact
stage/key/recipe identities and invalid states. A done row without its expected
artifact is corruption, not absence. Join keys in byte order across registry,
fetch items and membership, but do not plan ordinary extraction for that union.
Keep terminal source gaps, skipped outcomes, retained identity artifacts and
membership removals distinct. Pending, failed or inconsistent upstream work
retains its error/retry or reconciliation behavior; it is not a diagnostic
absence merely because `ListExtractInputs` returns only done rows.

## Planned items and serving

For selection version 1, eligible means exactly a final `active` member. Every
other disposition, and a key absent from the verified final snapshot, is
ineligible. Selection version 0 uses the explicit legacy eligibility rule above.
Registration does not change either rule. Classify each key before body
selection:

| Eligibility | Current fetch outcome                                     | Registered | Extract action                                             |
| ----------- | --------------------------------------------------------- | ---------- | ---------------------------------------------------------- |
| Eligible    | Verified `done`                                           | Either     | Normal component extraction                                |
| Eligible    | Terminal gap, no artifact                                 | Yes        | Existing absent-fetch diagnostic artifact                  |
| Eligible    | Terminal gap, no artifact                                 | No         | No extract item; preserve fetch gap                        |
| Eligible    | Missing or nonterminal fetch item                         | Either     | Fail reconciliation or retain upstream failure             |
| Ineligible  | Verified `done`                                           | Yes        | Terminal inactive-registration diagnostic gap, no artifact |
| Ineligible  | Verified `done`                                           | No         | No extract item; retain fetch as identity evidence         |
| Ineligible  | No done fetch, valid terminal outcome or no item required | Yes        | Existing absent-fetch diagnostic artifact                  |
| Ineligible  | No done fetch, valid terminal outcome or no item required | No         | No extract item                                            |

A registered `withdrawn`, `scope_removed` or `source_replaced` key with a
current done fetch cannot take the absent-fetch branch. Plan a terminal extract
gap item. Processing commits one `appendix_registration_stale` gap per frozen
registration, with the
[existing attribution](text-component-admission.md#complete-report), `Detail`
exactly `"appendix:" + id + ":inactive membership"`, in id order. It writes no
extract artifact, `body.json`, `text.json`, provisions or observations; there is
no selected-source claim. Verify the retained fetch's manifest and source-aware
identity, but never choose a body, consult OCR, parse attachments or infer
serving rights from that evidence. Do not transfer the registration to
`replacement_key`; that needs a reviewed registry edit in a new run.

Build presence stays eligible AND done fetch. All inactive diagnostics remain
coverage/release evidence and load no document, provision, relation, chunk or
embedding rows. Retained fetch artifacts keep their existing identity-only use.
Do not add excluded registry keys to build `expected_keys`: version-2 expected
keys remain active members plus retained removals, excluding replaced members.
Preserve existing removal, replacement, source-error and acceptance gates. An
attributed stale-registration gap remains separately blocking, including after
acceptance of a membership-removal gap. An active key with a done fallback fetch
and `source_unavailable` is still present; keep that fetch gap and normal body
admission rather than inventing absence.

## Artifact input identities

The component reader receives verified membership context and one trusted fetch
state: `present` supplies the source-aware document, bundle location and
expected committed manifest digest; `absent` proves no committed done fetch in
the complete current-run inventory and requires frozen registration membership.
Verify the expected key. A path, missing directory, failed lookup or artifact
assertion cannot establish either identity. A present but ineligible key uses
the terminal diagnostic above, never the ordinary artifact reader.

For normal eligible `present` extraction, `body_input_sha256` is the existing
`detector-inputs/1` lineage digest over the selected body's source, serving
choice and unchanged detector observations, including a completed check whose
OCR text was withheld. It binds selection before extraction and never changes
because selection later emits no provisions. The planned input digest is
`RecipeHash("extract-components-input", "1", body_input_sha256, registry_sha256)`.
The verified fetch digest remains inside that body lineage, binding appendix
inventory changes without changing either body-only hash.

For genuine `absent`, the planned input digest is exactly
`RecipeHash("extract-components-absent-input", "1", key, registry_sha256)`.
`key` is the exact document-key string, without normalization; the registry hash
is its bare digest. This domain binds registry membership and explicit absence
without inventing a fetch or body-input digest. Planning, processing and
admission use the same helper. Any current done fetch defeats this branch.

Absent processing does not call ordinary fetch lookup or body selection. Write
the required canonical `body.json` for the expected key and frozen body recipe,
with source `none`, false completeness, empty provisions, locators and gaps. Its
`inputs.members` and `inputs.candidates` are `[]`; `ocr`, `waiver` and
`mismatch` are null because no body selection consulted them. The detector
observation has `ocr_check.state: not_selected` and
`tree_transcription.state: no_pair` for VBPL, `not_applicable` otherwise,
without state payloads. Copy it to `text.json`, set `selected_text_source: none`
and omit source-specific payloads. Every registration is `stale`, has zero units
and false completeness, and keeps its expected file digest. `provisions.json` is
`[]`, the node map is `{}`, and `report.json` has one attributed blocking stale
gap per registration under the
[report rules](text-component-admission.md#complete-report). Aggregate flags are
`none` and false.

The artifact reader verifies that absence and its digest, then the ordinary
member, body, component and report checks against this exact diagnostic shape.
Return a verified diagnostic result, never a usable fetched document or body.
Reuse and adoption recheck the same trusted classification. Do not synthesize
metadata from a registry or mark an absent source observable in evidence. The
stale gap blocks release independently of fetch/publication gates.

## Identity and replay

Reuse existing trusted state instead of adding a membership field to artifacts
or a new persisted snapshot. For selection version 1, `membership_identity` is
the verified bare `final_hash`; it already binds disposition and replacement
identity. The verified fetch-close hash binds the joined fetch outcomes. The
current done fetch's expected artifact digest is `fetch_sha256`; no prior-run
artifact or filename substitutes for it. The declaration already freezes
`registry_sha256` and the extract/body recipes.

For an inactive registered key with a done fetch, its planned input is exactly
`RecipeHash("extract-components-inactive-input", "1", key, membership_identity, fetch_sha256, registry_sha256)`.
These are exact strings, without normalization; digests are bare lowercase hex.
The domain identifies a terminal gap, not an artifact format. The final hash and
fetch digest prevent an active extraction or a diagnostic for another retained
fetch from satisfying this item.

For opt-in selection version 0, compute `membership_identity` as
`RecipeHash("extract-components-legacy-membership", "1", key, source_list_hash, expected, exclusions)`.
`expected` is exactly `"expected"` or `"not_expected"`; `exclusions` is compact
JSON of the sorted distinct same-key legacy exclusion kinds, only
`scope_removed` and `withdrawn`, or `[]`. Derive both from the trusted
consistent legacy inventory, never an artifact claim. This internal digest adds
no default legacy writer field and does not alter historical legacy/v1 hash
helpers.

Normal eligible done-fetch items keep the existing component present-input
formula. True absent-fetch diagnostics keep the existing absent-input formula;
that domain binds registry membership, not active serving membership. Verify
eligibility and fetch state independently on every admission. Do not wrap normal
body inputs in the global final hash: unchanged content can be reused in another
eligible run after checking that run's own membership. Existing run-scope and
build inventory hashes bind the run decision; body identities continue to
exclude unrelated membership changes.

Use one context/classification helper for plan, process, reuse and concurrent
adoption. It verifies the frozen source-list mode, membership/close identities,
current fetch binding and registry declaration before choosing an action. Check
the planned input and current generation before work and at the normal commit
fence. An invalidated phase, changed fetch, changed mode or conflicting planned
input cannot silently become a new item type. Authorized retries replan under
their existing generation and phase-invalidation rules.

There is no reusable extract artifact for an inactive terminal gap. Reject one
supplied through an ordinary present or absent admission path. Missing
membership authority or a fetch lookup/read/integrity failure never authorizes
absence or membership repair. Actual-absence diagnostics must prove no committed
done input in the complete trusted inventory, including when the member is
active. A retained done fetch always defeats that proof. Body zero-node
verification runs only for the normal eligible extraction action; it cannot
authorize inactive serving.

## Atomic terminal diagnostics

Return `stage.Output{State: "gap", Artifact: nil, Gaps: gaps}` from
`stage/extract.Process`, with the full id-ordered slice above. Do not use
`stage.Item.Skip`: it represents only one gap. `stage/batch.go:RunBatch` already
copies the complete output slice into `stage.Commit`; without an artifact it
calls neither `Rows` nor `Resolve`. `stage/commit.go:commitItem` inserts each
gap and updates the terminal `run_item` in one generation/attempt-fenced
transaction. Its null artifact input preserves the planned input through the
existing `COALESCE` update. A failure inserting any gap rolls back all gaps and
the item.

`sql/gap.sql:InsertGap` distinguishes `(run_id, stage, item_key, kind, detail)`;
the appendix id in `Detail` preserves multiple registrations of the same kind.
Persist all of them at `stage = extract`, under the document key, before one
terminal item commit. Do not combine diagnostics into one detail or commit gaps
separately.

For `docx-appendices/2`, planning stores the action (`present`, `absent` or
`inactive`) on the workshop item in the same transaction as its input and recipe
hashes. Retries use that immutable action. A new plan must follow the existing
reset and generation rules. An unset action is invalid for `/2`; historical
contracts retain their prior behavior. Planning also stores a scope hash, which
binds the run's membership and close hashes to the item's key and action, and
the item's fetch manifest digest when it has a done fetch. Planning does its
fetch verification and body selection in a read-only snapshot before it takes
the run lock; under the lock it rereads the full authority and writes nothing
when that authority changed.

Each later check compares the stored scope hash with the run's current hashes
and the item's own fetch row. Only a mismatch falls back to the full inventory
read. At commit, validate the result shape and planned identity first, then
replay; a terminal replay ignores later authority changes. A new commit also
requires the current fetch digest to equal the stored one. A classification or
fetch change is a fenced terminal failure, neither superseded nor retryable. A
fenced processing failure keeps the ordinary terminal failure semantics: plain
`failed`, or one `invalid_source_data` gap whose detail equals the message. A
planned `inactive` item always commits plain `failed`: the commit check rewrites
the gap shape for every failure path, so an acceptable gap never replaces its
required stale-registration diagnostics.

For a successful planned `inactive` diagnostic, reject duplicate gap identities
before the first insert. Replay compares the complete canonical gap set in
addition to the existing state, message and artifact checks. Other terminal
items retain their existing replay rules because later stages may update their
gap rows. Compare `Kind`, `Detail`, `Source`, `Origin`, `Cause`, `Endpoint`,
`HTTPStatus` and `EvidenceRef`, using the existing empty-string-to-SQL-null
encoding. Exclude row ids, `accepted_at` and `note`. Identical replay is a
no-op; missing, extra, duplicate or changed gaps conflict before writes, never
silently repair a partial set.

## Focused proof

- For each excluded disposition, keep a current done fetch and registration.
  Require an id-ordered blocking diagnostic gap, no body/OCR/attachment work, no
  extract artifact and no serving rows. Include a replaced secondary beside its
  active primary; neither source nor registration is transferred.
- Distinguish active/done, active/terminal-gap, active/missing fetch,
  inactive/done and truly absent registered keys. Include a done baseline
  fallback carrying `source_unavailable`; do not label it absent.
- Reject forged absence beside retained done fetches, missing final/close
  hashes, altered phase bytes, mutable membership substituted for final, bad
  done bindings, partial done-only inventories and process/reuse classification
  different from planning. Verify authorized retry invalidation and terminal
  replay without an artifact.
- Change disposition, replacement key, done fetch digest and registry bytes
  independently; require the appropriate new diagnostic identity or admission
  refusal. Preserve normal body hashes and artifact input formulas after an
  unrelated membership edit while still checking current eligibility.
- With two inactive registrations sharing the stale kind, persist two gaps and
  one terminal item atomically. Inject failure on the second insert and require
  zero new gaps and no terminal update. Replay an identical result without an
  artifact; reject one missing, added or changed attributed gap, a changed
  planned context and a stale generation. Keep mutable acceptance notes out of
  result comparison.
- Pin selection-version-0 expected/exclusion projection and diagnostic digest;
  reject implicit legacy fallback on a version-1 run. Preserve historical legacy
  and v1 bytes and the existing phase, hand-over and build-presence proofs.
