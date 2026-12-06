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

The migrated detector keeps its name and stage-item subject. The
[frozen observation contract](gap-observation-contract.md) owns its semantics-2
identity, canonical entry and dependency state, complete collector, report shape
and manifest-proven absence rules. A repeated stale reason with changed later
dependencies opens a new occurrence. Missing, extra, duplicate or unbound
observations fail `detector_incomplete`.

That contract also owns complete-scan coverage and carried-finding validation.
This migration produces no carried `knowledge_stale` finding; other detectors
retain their coverage rules. Their carried severity comes from the current
specification before decisions and gates, without changing occurrence identity.

In observe mode the detector has severity `review`; legacy acceptance still
gates publication. In enforce mode it has severity `blocking`; only exact
`review_decision` matches accept its current findings. The observation and
fingerprint semantics are identical in both modes, so the mode switch does not
reset `first_rel`. Changed input, semantics, disappearance and return follow the
existing occurrence rules. No gap acceptance is inferred at evidence time.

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

Use findings schema 3 for opted-in runs and the historical schema 2 reader for
older evidence. The
[frozen inventory and export contract](gap-observation-contract.md#frozen-inventory-findings-and-export)
owns the eval snapshot, schema-3 bindings, three-field `run` group and raw
versus effective gap count invariant. Keep literal raw counts visible;
publication uses the shared policy gate, never an invented SQL acceptance.

Update producer, `Resolve`, release-row, upload and signing together under the
[consumer verification matrix](gap-observation-contract.md#consumer-verification-and-trust).
Only this migrated detector is recomputed from delivered observations; do not
claim to replay other detectors without their inputs. Go and Python share
synthetic accept/refuse fixtures. The signed findings and build hashes bind the
new proof; signed manifest and host activation formats need no new field.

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

Before enabling a first-sign profile, land
[manifest-only re-signing and its reachability proofs](corpus-release-recovery.md#re-sign-reachability-proofs).
Reader and producer support may land disabled while that dependency is pending.

1. M slice, observation: own `internal/knowledge/`,
   `apps/corpus/internal/detector/`, `apps/corpus/internal/stage/build/`,
   `stage/eval/`, `stage/evidence/`, `stage/releasechange/`, snapshot creation
   and tests. Add the public frozen profile, complete stale observations, eval
   gap inventory and schema 3 serialization. Enable only after all readers and
   transport are ready; new runs initially use observe.
2. M slice, gates and conversion: own `apps/corpus/internal/run/`,
   `apps/corpus/internal/cli/`, `apps/corpus/sql/`, generated store output if
   needed, `deploy/github/corpus_manifest.py`, `corpus_evidence.py`,
   `corpus_storage.py`, `corpus_upload.py`, their fixtures and release runbook.
   Land both validator versions and authenticated report transport before a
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
bytes. Record the
[fixed release boundary](../runbooks/corpus-gap-migration.md#enforce-boundary),
not a floating current-time condition. Additional kinds need their own named
migration, frozen input contract and conversion proof. There is no wildcard
migration.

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
network call is needed. Storage includes canonical stale entries and complete
observations, plus the local gap inventory; apply the
[proof limits and cost](gap-observation-contract.md#limits-and-cost).

Rollback serves a previously signed release through the normal release path;
never downgrade an enforce run or manufacture `accepted_at`. If worker rollback
cannot read the new snapshot, finish with the compatible worker or retain the
previous signed release. A new historical-policy run cannot cross the signing
cutover. Keep published evidence, conversion provenance and reviewed decisions
unchanged. Owner approval is not needed for the technical migration; actual
review decisions still require their recorded reviewer and reason.
