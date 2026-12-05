# Migrate gap acceptance to findings

Proposed implementation of the named migrations required by
[findings and reviewed knowledge](knowledge-loop.md#detectors). Start with law
`knowledge_stale`. Keep stage gap rows as detector observations and diagnostics;
move acceptance for this kind from a run-wide command to exact review decisions.
Framework gaps and every other law gap kind keep their existing contract.

## Named migration and gate

Add one closed registry migration, `knowledge-stale/1`, with kind
`knowledge_stale` and modes `observe` and `enforce`. The run snapshot freezes
the supported migration map and registry hash at creation. Historical absence
means no migration; an unknown name, mode or kind fails start and resume. No
command can switch a started run's mode. This is a write-path recipe change, not
a server-checked retrieval recipe or corpus schema change.

The migrated detector keeps its name and stage-item subject. Add
`stage_item: [stage, item_key]` to the findings subject validator. Its
discriminator remains the exact gap detail, `<entry id>:<reason>`. Semantics 2
fingerprints the canonical tuple of stage, item key, kind, detail, the canonical
referenced knowledge entry and the validator's observed dependency state. Hash
only that entry, excluding unrelated entries and review decisions. The
dependency state canonically encodes every dependency field of every document
and provision the entry names, regardless of which stale check fails first.
Include document identity, normalized number, text source, completeness and
baseline status; each named provision's own-text and heading hashes, ordered
ancestor anchors/heading hashes and ambiguity state; and the contract version.
Use explicit absence markers for every unavailable object and dependent field.
Read remaining present objects even when another document or anchor is absent. A
read error is an error, never an absence marker. A repeated first stale reason
with any changed dependency therefore opens a new occurrence.

`internal/knowledge/check.go:claim` currently returns on a number mismatch
before `compare` reads provision text. Add one complete observation collector
under `internal/knowledge` that reads through the same build transaction,
independently of verdict short-circuiting. The existing first-reason order
stays. Persist it with each stale record in the build's `knowledge-report.json`;
bind its encoding in the opted-in build recipe. Evidence reads these frozen
bytes, never reruns the validator against a mutable release. Match the complete
set of stale report records to the exact `build` gap rows, including target and
detail. Duplicate, missing, extra or unbound records fail `detector_incomplete`.
Do not hash timestamps or the whole build artifact into individual fingerprints.

The detector is complete only after a verified done build and valid complete
knowledge report. A manifest-proven absence of both `knowledge.yaml` and its
report means no entries and a complete empty observation. One present without
the other, or an unreadable report, is an error. A predecessor stage-item
subject is gone when this complete observation has no corresponding finding; an
unavailable observation fails this detector instead of inventing an empty set.
For a successful observation, `observed` counts distinct stage-item subjects in
the union of all current law knowledge report records and this detector's
predecessor findings, including subjects with no stale entry now.
`not_observable` and `excluded` are zero. Missing documents/provisions are
observable absence states; an incomplete scan fails rather than reporting
partial counts. No new carried `knowledge_stale` finding is produced by this
complete scan. Other detectors keep their existing carry rules.

When generic evidence computation carries a finding, refresh its severity from
the current detector specification before applying decisions or release gates.
Never retain observe-mode severity in an enforce run. A missing current
specification is incomplete evidence. Preserve key, fingerprint, semantics and
`first_rel` so this refresh does not manufacture a new occurrence.

In observe mode the detector has severity `review`; legacy acceptance still
gates publication. In enforce mode it has severity `blocking`; only exact
`review_decision` matches accept its fired or carried findings. The observation
and fingerprint semantics are identical in both modes, so the mode switch does
not reset `first_rel`. Changed input, semantics, disappearance and return follow
the existing occurrence rules. No gap acceptance is inferred at evidence time.

Use one `GapAcceptancePolicy` function keyed by the frozen snapshot for
`run.AcceptGaps`, `run.Publishable` and `cli.readReleaseRun`:

- Observe and historical runs require `accepted_at` for every gap as today.
- Enforce runs refuse `corpus accept-gaps CC REL --kind knowledge_stale`; they
  require one matching current finding for every migrated row, and no open
  blocking finding, including carried ones. Missing evidence is a refusal.
- Unmigrated rows always require `accepted_at`. An enforce-migrated row must
  have null `accepted_at`; `release-row` and `Publishable` refuse otherwise.
  Keep those raw rows visible in gap diagnostics. `--kind` is already mandatory
  on `accept-gaps`; there is no unfiltered acceptance path.

Do not mark migrated rows accepted in SQL to satisfy an old counter. Preserve
raw `unaccepted_gaps` as the literal database count. An additional versioned
gate record carries the effective counts, so a new writer cannot mislead an old
signer into waiving a rule it does not understand.

## Frozen evidence and release validation

Use findings schema 3 for opted-in runs. Keep the schema 2 reader for historical
releases. Schema 3 adds `gap_policy` with the named migration modes and a
`stage_gaps` array. Each sorted row has `stage`, `item_key`, `kind`, `detail`
and `finding_key`; `finding_key` is null for unmigrated rows. It covers every
non-evidence-stage gap from the inventory used by the selected evaluation. Bind
that inventory's bytes and the migration policy in the evidence input hash. Copy
it into the evidence artifact and verify it again at `Resolve` and release-row.
Do not omit a row because it was accepted. Preserve the existing 16 MiB findings
bound; exceeding it fails, never truncates.

`release.json.run` gains `gap_policy` and `effective_unaccepted_gaps` together
for schema 3. `gap_policy` must equal findings' policy and the run's frozen
snapshot. `effective_unaccepted_gaps` counts only unmet legacy acceptances;
blocking findings are a separate mandatory gate. Keep `unaccepted_gaps` for
operator diagnostics. Go and Python both require the count invariant
`unaccepted_gaps = effective_unaccepted_gaps + enforce_migrated_rows`, where
`enforce_migrated_rows` is the number of distinct `stage_gaps` rows whose kind
is enforce-migrated. Observe mode has no enforce rows and requires both counts
zero at publication. Carried findings are not raw gap rows and do not enter this
sum. Require nonnegative integer counts and reject duplicate inventory rows. The
run is complete only when the invariant and both gates pass, in addition to
existing item, pause and evaluation rules.

Update `deploy/github/corpus_manifest.py` and `corpus_evidence.py` together. For
schema 3, validate the closed policy, expected detector entry and mode's
severity, complete migrated row-to-finding coverage and finding identity, then
require zero effective legacy gaps and no open blocking findings. Findings may
be carried without a current gap; those still gate. Schema 2 allows neither new
run field and still requires zero raw gaps. A schema 3 policy cannot omit its
expected detector or claim observe while reporting enforce-mode counters. No
reader accepts a half-present policy pair. Go and Python share synthetic
accept/refuse fixtures. The signed findings hash binds the new fields; the
signed manifest and host activation format need no new field.

## Convert existing acceptances

Add the offline command:

```sh
corpus findings migrate-gaps CC REL --kind knowledge_stale --out FILE \
  --knowledge FILE --reason-code CODE --reason TEXT \
  --review-date DATE --reviewed-by primary
```

Use an observe-mode release with verified done evidence. In one read-only
workshop transaction, verify the run/build/evidence identities, take its
accepted gap rows and match each to exactly one schema 3 finding and frozen
stale record. Only `accepted_at != null` rows of the named kind become
candidates. Record unaccepted and unmatched counts; an accepted row without
exactly one finding refuses the entire export. Record the source evidence digest
and accepted-row snapshot in an adjacent local provenance file, not in new
knowledge fields. Never infer historical acceptance from today's kind, or from
another release.

Emit ordinary `review_decision` entries with the exact key, fingerprint,
semantics and `first_rel`. Derive each id as `migrated-` plus the first 48 hex
digits of the hash of canonical `[finding_key, first_rel]`, then sort by id.
Read `--knowledge FILE` once, read-only, and validate candidate ids and
occurrence identities against that full file and one another; refuse any
collision rather than truncating or renaming an entry. The explicit reason and
review metadata pass the existing knowledge validator; do not copy old free-text
notes into Git. An already identical decision is idempotent; an id or occurrence
conflict stops export. Write with exclusive creation, no partial output, and
never edit the source knowledge file directly. The primary reviews and merges
the candidates under the normal 500-entry bound before starting the enforce run.
Automatic conversion is evidence preparation, not a new human judgment.

## Delivery and rollback

1. M slice, observation: own `internal/knowledge/`,
   `apps/corpus/internal/detector/`, `apps/corpus/internal/stage/build/`,
   `stage/evidence/`, `stage/releasechange/`, snapshot creation and tests. Add
   the named policy, frozen stale observations and schema 3 serialization; new
   runs initially use observe. No enforcement without the next slice.
2. M slice, gates and conversion: own `apps/corpus/internal/run/`,
   `apps/corpus/internal/cli/`, `apps/corpus/sql/`, generated store output if
   needed, `deploy/github/corpus_manifest.py`, `corpus_evidence.py`, their
   fixtures and release runbook. Land both validator versions before producing a
   first-sign schema 3 release. Implement the shared gate and export command.
3. S data slice: publish and activate an observe release under the legacy gap
   gate. Only after production is settled on it, convert accepted rows, review
   and merge the ordinary knowledge decisions. Keep observe as the compiled
   default throughout this step; do not pre-pin a release that may fail.
4. S cutover PR: own the new-run snapshot policy in `apps/corpus/internal/run/`
   and `stage/`, Go release validation, `deploy/github/corpus_rules.py`, parity
   fixtures and the release runbook. Flip the compiled default to enforce and
   pin the already-active observe release identity in both validators. Verify
   production still matches that release before landing; otherwise rebase the
   conversion and boundary on the current active observe release. Finish or
   abandon pending observe runs, then start a new enforce run against that
   predecessor. A changed stale dependency requires a new review.

Observation and gate support can land together, with observe as their only
new-run default until the cutover PR. After cutover, every new first-sign
release must carry enforce mode; only previously signed releases retain
historical validation. Missing policy, an omitted migration or a newly
back-dated observe run cannot bypass the boundary. Re-signing preserves signed
bytes. Record the fixed release boundary in the runbook, not a floating
current-time condition. Additional kinds need their own named migration, frozen
input contract and conversion proof. There is no wildcard migration.

Tests prove repeatability across row order, the same detail with changed entry
or observed dependency, multiple stale entries on one document, removed entries,
reappearance, unmatched decisions and observe-to-enforce occurrence continuity.
Inject missing/extra gaps, stale records, missing detector entries, policy
mismatches and a forged accepted timestamp. Test both publication callers and
Python signing with mixed migrated/unmigrated rows. Conversion tests cover
idempotence, earlier-occurrence ids in the knowledge file, conflicts, no
accepted rows, missing evidence and changed workshop identity. Hold the first
mismatch fixed while changing later text and ancestor fields; acceptance must
end. Check exact observation counts, carried severity refresh, mixed-gap count
arithmetic and a bridge replaced before cutover. Use synthetic rows; retain
historical schema 2 fixtures.

Run touched unit tests, PostgreSQL acceptance/release-row tests, the Go/Python
fixture suite, `python3 -m unittest discover -s deploy/github -p '*test.py'`,
`make test-proof` and `make pre-push` for implementation. No source or model
network call is needed. Storage adds one small observation digest per stale
entry and one inventory row per gap, within the existing sidecar bound.

Rollback serves a previously signed release through the normal release path;
never downgrade an enforce run or manufacture `accepted_at`. If worker rollback
cannot read the new snapshot, finish with the compatible worker or retain the
previous signed release. A new historical-policy run cannot cross the signing
cutover. Keep published evidence, conversion provenance and reviewed decisions
unchanged. Owner approval is not needed for the technical migration; actual
review decisions still require their recorded reviewer and reason.
