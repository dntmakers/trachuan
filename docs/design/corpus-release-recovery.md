# Corpus release recovery

Manifest-only re-signing is implemented. Explicit recovery authorization and the
host transition are proposed: recover law production with an explicit signed
transition when a manual restore or an expired rollback target makes the
ordinary predecessor check impossible. Re-signing preserves the original content
authorization; first signing still applies every current release gate.

[Corpus release](corpus-release.md) owns the ordinary path,
[activation record](activation-record.md) owns crash recovery and database
protection, and [release evidence](release-evidence.md) owns the evaluated
predecessor. Recovery does not claim that an unsigned manual database was
evaluated or that its contents equal a published release.

## Re-sign from the signed manifest

An empty workflow `release_sha256` selects re-signing. Resolve `<cc>-<rel>`
once, fetch by OCI digest and verify its canonical manifest and Sigstore bundle
with the current signer policy. Require the requested country and release and
the dispatched `report_sha256` to match that verified manifest. Keep the checked
bytes through signing. Missing, malformed, unsupported or unverifiable input
fails before signing or moving a tag.

Copy the verified manifest. Only `commit`, `sequence`, `heading_review` and the
recovery envelope below may change. All other fields and their presence stay
identical, including `previous`, report and dump metadata, recipes, schema,
heading evidence, release evidence and changes projection. Derive heading review
only from the reviewed repository file, as in ordinary signing. Remove any old
`recovery` envelope unless this dispatch supplies a new recovery request.

Do not reconstruct the manifest from bucket objects, fetch the previous report,
look up historical fixtures or call `check_remote`. Do not apply today's report,
warning or detector gates to an already authorized report. A newer validator
cannot invalidate an otherwise supported historical rollback. A first signing
uses a nonempty release pin, refuses an existing release tag and retains its
object, evidence, recipe and comparison checks. A job interrupted after pushing
the release tag continues through the re-sign path.

Select this branch before storage, report/fixture checks or
observation-validator imports. An unavailable new observation profile must not
prevent re-sign module loading. Shared signature and manifest validation,
country/rel/report pin, supported manifest schema and production sequence checks
remain mandatory. Immutable-field comparison after reconstructing bucket inputs
protects content; it does not prove the re-sign workflow can reach its
publisher.

`resign-check <cc> <rel>` only verifies the signed manifest and prints the
dispatch command. It takes no upload directory, prints no drift and must not
call `manifest_fields`, read local release/report files or consult fixture
history. First-signing validation stays separate.

Re-signing needs GHCR and Sigstore, but no S3 objects. Host activation still
needs the dump for a new restore and still checks current compatibility and
catalogs. A missing dump cannot be recreated from a signature. Content changes,
including an evaluation fix, need a new build, report and `rel`.

`corpus_resign.publish_resign` keeps the existing production sequence rule for
an ordinary re-sign. If the release tag is ahead of production, require its
signed `previous` to name production before signing; a tag left ahead by a
failed production move needs
[re-sign recovery](../runbooks/release-resign-recovery.md). A recovery request
uses the explicit production pin below instead. Both paths require the new
sequence to exceed the verified production sequence before moving the tag.
Dispatch a new workflow run for a new sequence; GitHub keeps `run_number` on a
rerun of the same run ([GitHub contexts][github-contexts]).

## Explicit recovery authorization

Add optional workflow inputs `recovery_from` and `recovery_production_sha256`.
Require both or neither. `recovery_from` is the expected serving release, using
the manifest's country and release grammar; it is not a database name or SQL
fragment. The other input is the SHA-256 of the exact verified current
production manifest bytes, not its OCI artifact digest.

Inside the existing signing concurrency group, capture and verify production.
Re-resolve its tag immediately before signing and before promotion; fetch and
verify any changed digest and require the manifest hash to equal the supplied
pin at both gates. A changed production refuses the job without publishing a
recovery authorization. Concurrent publishers outside that group remain a
compromise of release authority, as for ordinary publication.

The signing job adds this optional member to a version 1 law manifest:

```json
{
  "recovery": {
    "expected_active_database": "corpus_vn_20261118_2",
    "production_manifest_sha256": "<64 lowercase hex>"
  }
}
```

The object has exactly these two keys. The expected database is derived from
`country` and `recovery_from`, must have a valid same-country release name, and
must differ from the target database. Refuse nulls, unknown keys, malformed
hashes and a recovery member on any other corpus kind. This member is a signed
activation instruction, separate from the immutable evaluated predecessor. Never
derive it from `release.json`, a report, public status or an old recovery
member. The signing workflow's write authority authorizes this exception.

A first signing with recovery still compares its selected report and evidence
with the verified production release. It never substitutes the manual database
as the evaluation baseline. A re-sign with recovery still copies every immutable
field of the verified target manifest. Both require the explicit production pin;
neither needs public status to be available to authorize a repair.

Add `--recovery-from <rel>` and `--recovery-production-sha256 <hash>` together
to `scripts/corpus-upload.sh` and `corpus_upload.py`. Real upload replaces only
the public-status equality check with the explicit request: verify the pinned
production manifest and require the report's previous identity and report hash
to match it. Keep all other validation, lock, empty-prefix and receipt checks.
Dry-run stays local and prints the supplied recovery pins without claiming to
have verified current production.

Extend `corpus_production.py` with `recovery-check <cc> <rel> --from <rel>` and
an optional upload directory. It verifies production and, for a re-sign, the
target, prints both identities and hashes, and prints the pinned dispatch
command. For a new target, require the upload directory and print the two upload
flags alongside the ordinary first-signing pins. A public-status read is a
labelled observation only: a response cannot replace the explicit source, and an
unavailable endpoint cannot block disaster recovery. The helper signs, uploads
and changes nothing. Ordinary `resign-check` prints no recovery inputs.

## Host transition

[Corpus recovery on the host](corpus-release-host-recovery.md) owns execution,
record loss, both predecessors' retention and replacement of a blocked
operation. It binds the signed source before restore and swap, protects names
without inventing lost OID evidence, and keeps discovery of newer authorizations
independent of the old operation's dump and compatibility.

## Recovery procedure and limits

1. Identify the verified production manifest, the intended target and the actual
   pointer release. If a manual database has the same name as the target and
   cannot pass ordinary adoption, select a different signed target or a fresh
   fully evaluated release. Keep the manual database intact.
2. Use ordinary re-signing for an already serving, adoptable pipeline release or
   an eligible retained rollback. Use explicit recovery for a restore whose
   evaluated predecessor differs from the actual pointer. Never retag production
   by hand or rewrite a report to make identities match.
3. Run the read-only helper, review its target, source and production pin, then
   dispatch the printed request. If any pin changes, obtain a new request. A
   changed required binding follows the host's
   [recovery invariant](corpus-release-host-recovery.md#recovery-invariant);
   issue a newer verified fresh-name request rather than editing state.
4. Finish only when the verified production manifest, host active record and
   successful release result name the new manifest, and the no-cache public
   status endpoint names its `rel`. Public status is serving evidence, not
   activation authority. The next ordinary upload uses that release's original
   signed report. A candidate frozen against another report needs a new run.

If no signed target is usable, create a fresh evaluated release using the report
of signed production as its selected predecessor. Missing signed predecessor
artifacts must be recovered from verified copies; recovery does not invent
reports, waive quality gates or authorize unsigned manual contents. Lost host
state still needs [bootstrap](pull-deployment-bootstrap.md#bootstrap). A missing
pointer row still needs owner repair; this path compares an existing pointer.

The recovery costs one ordinary restore when the target is not retained, and
retains both displaced databases under the existing disk budget. It adds no
service, periodic job or production credential. PostgreSQL executes archive SQL;
a signature authorizes those bytes and `--no-owner` does not sandbox them
([PostgreSQL pg_restore][pgrestore]). Keep the existing restore-owner boundary.

## Implementation and proof

- Implemented: an empty release pin selects the re-sign workflow step.
  `corpus_pin.py` saves the checked source pair in the run's private directory;
  `corpus_resign.publish_resign` reverifies those bytes rather than resolving
  the release tag again, then copies the manifest. Both paths publish through
  `corpus_sealed.publish_and_promote`: the sealed handoff, a read-back of the
  pushed artifact, a check that the release tag still names the pushed digest,
  and a production move by that digest. `corpus_resign.publish_resign` is a
  separate entry point from `corpus_publish.publish`, which is first-sign only,
  so the re-sign path imports no storage, report, fixture, comparison or
  observation module; `corpus_manifest_schema.py` holds the manifest reader both
  use. `corpus_manifest.py create`, `corpus_previous.py`, `corpus_storage.py`
  and the workflow download step run only for first signing.
- `corpus_production.py`, `corpus_dispatch.py`, `corpus_upload.py` and
  `scripts/corpus-upload.sh`: bind the two recovery inputs, implement the helper
  and preserve ordinary settlement checks. Recheck production before signing and
  promotion. Keep source verification through the current
  [Cosign policy](signed-release-inputs.md#trust-and-verification), checking the
  blob, bundle, certificate identity and issuer ([Sigstore
  verification][sigstore-verification]).
- Add the same closed recovery shape to `corpus_manifest.validate_manifest`,
  `deploy/host/updater/deploy_corpus_verify.py` and
  `internal/releaseverify/manifest.go:validateLaw`. Shared reader fixtures must
  prove identical law acceptance and frameworks refusal.
- Implement host transitions and their regression matrix in
  [host recovery](corpus-release-host-recovery.md#implementation-and-proof),
  including lost records, retirement identities, confirmed clocks and
  blocked-operation replacement.
- Prove re-signing with S3, historical fixtures and `check_remote` unavailable;
  report, recipe, sidecar or schema drift must still be impossible. Refuse wrong
  report pins, signatures, identities, production pins, extra recovery keys,
  cross-kind sources and a source equal to the target. Prove that ordinary
  signing still executes every current gate. Implemented for manifest-only
  re-signing in `corpus_resign_test.py` and
  `corpus_resign_reachability_test.py`; the production pin, recovery key and
  source cases arrive with explicit recovery.
- Prove that `resign-check` does not reconstruct local inputs (implemented), and
  that `recovery-check` prints the verified production pin for both an already
  signed target and a fully evaluated first-signing candidate. Use only
  synthetic 2099 releases for host proofs.

## Re-sign reachability proofs

Use synthetic signed fixtures for both findings schema 2 and schema 3 observe.
Prove the workflow, helper and publisher paths, not just field comparison:

| Case                                   | Result with bucket and new observation validator unavailable  |
| -------------------------------------- | ------------------------------------------------------------- |
| Re-sign either already signed fixture  | Succeeds; immutable values and field presence unchanged       |
| Compatible retained rollback to either | New authorization succeeds without sidecar/profile validation |
| Fresh restore to either                | Re-sign succeeds; activation still needs the dump             |
| First-sign new schema 3 candidate      | Fails closed before signature or tag                          |

Trap storage, historical fixtures, comparison and observation-validator entry
and import paths so reaching any fails a re-sign test. Verify retained host
activation from an intact OID/digest binding; a missing dump blocks fresh
restore. Refuse wrong signatures, country/release/report pins, unsupported
manifest schemas and invalid sequences. First signing must still execute the
[consumer contract](gap-observation-contract.md#consumer-verification-and-trust).
These proofs must pass before enabling the new first-sign profile.
`corpus_resign_reachability_test.py` holds the signing-side proofs; the host
activation checks above are not part of it.

## Rollout and rollback

Manifest-only re-signing can ship independently of optional recovery inputs. Its
isolated branch and reachability proofs are mandatory before the
[gap observation first-sign profile or cutover](gap-observation-contract.md#compatibility-and-rollout).

For explicit recovery, ship all three manifest readers and follow the host's
[compatibility, floor and record migration order](corpus-release-host-recovery.md#release-order-and-rollback)
with signing recovery inputs disabled. Install the matching local verifier
before fetching such a release as a build or review input.

Then enable explicit recovery inputs, uploader and helper while keeping the
manifest-only branch. Update `docs/runbooks/release-restore.md` and
`docs/runbooks/corpus-restore-manual.md` in those implementation slices,
including the helper commands and host settlement evidence. Run signing Python
tests, reader parity tests, host PostgreSQL proofs and `make pre-push` before
enabling the workflow. Do not run a real recovery as a test.

To stop rollout, disable new recovery dispatches and keep the compatible host
and readers. Do not remove the field from a pending operation or lower the
stored sequence or release floor. Supersede a bad target with a higher signed
sequence through the host's
[verified replacement path](corpus-release-host-recovery.md#fetch-before-resuming-a-blocked-operation).
Ordinary re-signing of an active release removes a historical recovery envelope.
Keep manifest-only re-sign reachable during rollback. Do not restore the former
bucket reconstruction path while stricter first-sign gates remain enabled:
unchanged signed content alone does not preserve historical rollback
reachability.

[github-contexts]:
  https://docs.github.com/en/actions/reference/workflows-and-actions/contexts#github-context
[pgrestore]: https://www.postgresql.org/docs/18/app-pgrestore.html
[sigstore-verification]: https://docs.sigstore.dev/cosign/verifying/verify/
