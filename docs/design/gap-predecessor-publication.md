# Opted-in predecessor publication boundary

The [predecessor ingest contract](gap-predecessor-verification.md) owns the
frozen run capsule. This note owns current release identity and production
publication, including the independent process that actually signs. Both are
required before enabling the
[gap observation profile](gap-observation-contract.md).

## Current and historical release names

A current opted-in run uses a valid Gregorian date in years 0001 through 9999
and a mandatory canonical positive ASCII suffix: full match
`[0-9]{8}_[1-9][0-9]*`. Country is two lowercase ASCII letters, with publication
still restricted to supported countries. The full ASCII database name
`corpus_<cc>_<rel>` must fit within 63 bytes. Reject overflow before creating a
run or database; never truncate, normalize or alias a name. This current-name
rule applies to opted-in start and resume, including `no_previous` runs; the
latter remain nonpublishable for their separate explicit absence decision. The
[REL storage capability](gap-rel-storage-compatibility.md) is an additional
gate: schema 9 still cannot store `_100` or a projected predecessor above 11
bytes. Short representable opted-in runs and enabled wide-template runs are
distinct paths. Name validation alone enables neither storage nor publication.

A historical predecessor uses the
[signed law grammar and order](gap-finding-validation.md#release-names-and-occurrence-order),
which permits a bare valid date and arbitrary positive suffix length within
proof byte limits. Do not apply the current database-name length/suffix rule to
historical evidence or create a predecessor database to validate its name.
Compare suffixes by length and lexical value, without integer conversion.

Select the rule before `run.validateRel`, a database-name guard, report decision
parser or release ordering can interpret/reject a name. An opaque parameterized
country/rel lookup determines an existing run's frozen policy; a new run uses
the compiled creation policy. Recheck mode/state under the run lock. Validate
the current name and extracted predecessor name under their respective rules
before comparison; repeat for frozen names on resume and at each proof consumer.

Use one current-name predicate in opted-in start, build database creation/lock/
rename, release-row's pre-lookup argument validation and run lookup, Python
upload/dispatch, workflow input validation and `corpus_publish.py` first
signing. Release-row must select the policy before its existing
`build.DatabaseName` argument gate; it cannot reject `_100` before reading the
frozen policy. Parameterize lookups and require exact country/rel/name equality
throughout. No layer may admit `_01`, a bare current date or a name another
layer rewrites. The workflow must apply this profile's checked predicate, not
just its existing `[0-9]{8}_[0-9]+` shell expression.

Non-opted-in new/resumed runs, unrelated local diagnostics, historical readers
and the already-signed manifest-only re-sign path retain their existing name
semantics. Choose the first-sign branch from verified registry state, not the
presence of a local manifest, an empty pin or caller assertions. A previously
signed historical bare-date release can therefore still take its historical
re-sign path without becoming an eligible new opted-in release.

For `cc = "vn"`, `corpus_vn_` uses ten bytes. This matrix tests name grammar and
identifier bounds; passing it still requires the linked storage capability and
reader/floor gate at workshop, projection, marker and publisher boundaries:

| Release value                   | Current opted-in                       | Historical predecessor |
| ------------------------------- | -------------------------------------- | ---------------------- |
| `20990101`                      | Refuse: mandatory suffix missing       | Admit                  |
| `20990101_01`                   | Refuse: noncanonical suffix            | Refuse                 |
| `20990101_100`                  | Admit                                  | Admit                  |
| `20990229_1` or `00000101_1`    | Refuse: invalid date/year              | Refuse                 |
| `20990101_` plus 44 ASCII nines | Admit: full database name is 63 bytes  | Admit                  |
| Same prefix plus 45 ASCII nines | Refuse: full database name is 64 bytes | Admit                  |

Also test valid leap days, suffixes beyond int64 and the shared 5000/5001-digit
predecessor ordering vectors. Large canonical suffixes within the current byte
bound pass without numeric conversion; predecessor suffixes are not narrowed to
that bound. A rejected current name leaves no run, database, upload or tag.

## Local preparation and verified predecessor context

`corpus_manifest.py validate` and `corpus_upload.py --dry-run` perform local
shape, hash, profile and current-observation checks with their existing output.
They remain offline and establish no signed predecessor, occurrence/carry
correctness, production eligibility or full K/V verdict.

Production upload and initial signing verify the explicit predecessor rel via
`corpus_registry.release` and existing signature policy. Current report previous
country/rel/report hash and findings/changes `predecessor_rel` must match that
signed identity; predecessor findings/identity hashes match signed evidence.
Hash the fetched report/findings bytes and apply the ingest contract's exact
binding, absence and occurrence rules, including predecessor findings' own
`predecessor_rel = manifest.previous`, before K/V. Compare signed identity hash
to current changes bindings without downloading that identity stream again.

The current `verified_previous` returns `prior` and assigns opt-in
`sidecars['previous_findings']`. Its opted-in result must instead be a typed
verified context holding that signed manifest result, checked report/findings or
signed absence and actual byte hashes. Raw dictionaries, assigned sidecar
fields, serialized `verified` markers and missing context cannot satisfy K/V.
Keep the historical helper branch. Only the exact manifest-backed values may
enter proof computation, regardless of forged caller dictionary fields.

Production upload consumes this context and runs full K/V before upload or
dispatch. Initial signing independently repeats that work in the publisher as
specified below. Missing promised findings fail. Never query a workshop or
substitute another predecessor through a floating tag. Settled-production and
sequence comparisons remain separate gates inside the workflow concurrency
group. Manifest-only re-signing retains its
[required independent path](corpus-release-recovery.md#re-sign-from-the-signed-manifest).

## The process that signs owns verification

The [release workflow](../../.github/workflows/corpus-release.yml) invokes
`corpus_manifest.py create` and `corpus_publish.py` as separate processes.
[`corpus_publish.publish`](../../deploy/github/corpus_publish.py) calls
[`sign`](../../deploy/github/signing.py) and then
[`push`](../../deploy/github/publish.py). A verified context held by `create`
does not cross that boundary. A preexisting local `manifest.json` carries no
proof that `create` ran, and a previous local validation cannot authorize it.

For first signing, `publish()` itself must capture and validate its inputs,
reestablish the typed signed predecessor context, and run full K/V before its
first call to `sign()`. Bind dispatch report/release pins, repository, commit,
country/rel, current build/policy and every manifest content field against the
exact captured report, release row, build manifest/record, optional knowledge
report and evidence members used by K/V. Derive repository, commit and sequence
from the workflow's authorized inputs/run number, never unchecked candidate
fields; retain the existing heading-review rule. Recompute the expected manifest
from those checked inputs/envelope values and require exact canonical equality
with the candidate manifest, including evidence hashes, report/build/dump
identity, recipes, predecessor and projection. A candidate manifest cannot omit
the opt-in profile to select a weaker publisher branch.

The publisher's typed prepared result holds the exact candidate manifest bytes
and digest, exact bounded JSON byte snapshots, streamed sidecar hashes/checked
records and the verified predecessor context. Read selected input members once
through checked descriptors; copy/decode/hash from those reads, not a later
pathname reopen. Stream large files under the proof limits and retain only the
checked records/digests needed for K/V. The manifest signs those exact digests;
report, sidecar or build files changed afterward are not read again by signing
or push. No proof input is taken from `create` process memory or an unverified
caller digest. Ignore unrelated input-directory files.

Publication must remain safe when files were replaced between `create` and
`publish`: `publish` validates the replacement snapshot and refuses any broken
binding or K/V proof. A replacement that independently satisfies every pinned
byte/hash and proof check is simply the same authorized content. Never skip
verification because `manifest.json` already exists or `create` succeeded.

## Immutable signing and registry handoff

Initial signing runs on the workflow's `ubuntu-24.04-arm` Linux runner, with
Python memfd/fcntl support, pinned Cosign v3.1.4 and ORAS v1.3.6. Reuse
[`verifyBytes`' existing ceilings](../../internal/releaseverify/verify.go):
manifest at most 1 MiB and bundle at most 2 MiB, checked before decoding. Only
these two small outputs use memfds; large proof sidecars remain streamed under
the [proof limits](budgets.md#release-proof-inputs).

Before K/V, put the exact captured manifest bytes into a publisher-owned memfd
created with `MFD_ALLOW_SEALING`. Apply and check `F_SEAL_WRITE`, `F_SEAL_GROW`,
`F_SEAL_SHRINK` and `F_SEAL_SEAL`; unavailable or failed sealing refuses first
signing. These are the supported
[Python memfd API](https://docs.python.org/3/library/os.html#os.memfd_create)
and [fcntl seals](https://docs.python.org/3/library/fcntl.html), whose
[per-inode immutable-content rules](https://man7.org/linux/man-pages/man2/F_ADD_SEALS.2const.html)
apply to every descriptor for the file. File modes or a final hash check alone
are not a substitute for this immutable handoff. The
[offline synthetic proof](gap-signing-handoff-proof.md) exercises the exact
pinned Cosign sign/verify and ORAS descriptor chain with networking disabled; it
establishes byte transport, not production OIDC/transparency policy.

Use a corpus signing wrapper, not the all-in-one `signing.sign()` sequence that
verifies its mutable output path immediately. First signing and manifest-only
re-signing both publish through this wrapper. Image, rollback and frameworks
signing keep `signing.sign()` unchanged. Reuse the pinned Cosign v3.1.4 and
existing workflow identity/issuer/source checks; this wrapper changes only the
corpus byte handoff.

Create a second publisher-owned, initially unsealed memfd for bundle output.
Invoke `cosign sign-blob` in a publisher-owned private cwd, with only the sealed
manifest and writable bundle fds inherited, using their `/proc/self/fd/<n>`
paths. Enforce the existing bundle ceiling with the signing child's
`RLIMIT_FSIZE` before exec, plus bounded stdout/stderr and the existing command
deadline. Never give this child a mutable caller manifest path or a bundle
pathname it could replace.

After that child exits successfully, check actual nonempty bundle size, seal its
descriptor against write/grow/shrink/further seals, then read/validate the
bounded bytes. Only now invoke `cosign verify-blob` on the same sealed manifest
fd and this sealed bundle fd under existing production identity policy. Pass
only those two fds; use a publisher-owned private cwd. Verify the bundle digest
against the captured bytes used below. A pathname reopen, verification before
bundle sealing, dropped fd or unsupported handoff refuses publication. No
mutable copy may become authoritative between Cosign output and verification.

For the existing fixed OCI layer names, the publisher owns a fresh private
staging directory with generated `manifest.json` and `manifest.sigstore.json`
links to its sealed `/proc/self/fd/<n>` descriptors. Only the publisher creates
these internal links; accept no caller-provided link or staging directory. Pass
both descriptors explicitly to the `oras push` child and use only this
publisher-owned staging directory as its cwd. Keep the sealed descriptors open
through successful push, then close them and remove staging. Thus path
replacement in the input directory, `create` outputs or sidecars cannot change
the bytes signed, verified or pushed. Never fall back to reopening the original
paths if a tool cannot use this handoff.

The manifest and bundle are the same sealed pair throughout sign, verification
and push. Take the pushed manifest digest from the `oras push --format json`
output, require the fetched manifest to hash to it, confirm the published OCI
layer digests/names equal that pair, and require the release tag to still name
that digest before advancing the production tag by that digest. Recovery after a
failed first sign is in
[the runbook](../runbooks/release-first-sign-recovery.md). Existing
production/sequence/source rules still apply. Keep the already-signed re-sign
branch separate and reachable; do not make historical recovery depend on these
new first-sign proof validators.

## Signer-entry tests and enablement

Drive `corpus_publish.publish()` and its CLI boundary independently of `create`,
with synthetic object-store/registry transports and instrumented sign/push
children. A test of `corpus_manifest.create` alone is insufficient. Cover a
preexisting manifest, missing verified context, omitted policy, corrupted
current knowledge/sidecars and replacement of manifest/report/sidecars between
the two workflow commands. For each invalid proof, assert the actual publisher
entry refuses before either sign or push is invoked.

Mutate bytes served at the actual `{cc}/{previousRel}/findings.json` object key
that the publisher's `load_previous_findings` GETs, retaining consistent
size/ETag but the original signed hash. Require failure in the publisher entry,
not merely in a helper or a local file overwritten by the fetch. Inject forged
`sidecars['previous_findings']` and prove K/V receives only values verified in
that publisher process. Spy on fresh predecessor verification after every
process entry; no result cached by `create` may authorize publication.

After capture, replace the caller's original manifest and sidecars at controlled
events. Assert sign/verify/ORAS receive the sealed original pair and K/V uses
the captured proof; alternatively a detected mismatch must stop publication.
Attempt write, grow and shrink through retained descriptors and child opens:
seals must refuse them. Test descriptor inheritance and exact OCI layer
names/digests on the Linux signing environment. Test sealing failure,
unsupported handoff, wrong pushed layer and cleanup on every exit, with no
production-tag advance.

Run the Go/Python shared fixtures and all `deploy/github/*test.py` tests, plus
the workflow command-order/entry tests. Keep first-sign guards until publisher
verification, current identity parity, sealed handoff and manifest-only re-sign
reachability checks pass. This adds no signed manifest field, service or host
payload. Apply the existing proof byte/disk limits; measure publisher RSS before
enablement, with large sidecars streamed rather than retained in memfds.
