# Control frameworks: release

How a frameworks release goes from the MacBook to the host. It follows the law
path of [corpus release](corpus-release.md) and
[pull deployment](pull-deployment.md) step for step; this file names only what
differs for the kind. The identity rules (manifest, channel, first release,
pointer table) are in [frameworks](frameworks.md#release-and-deployment) and the
places licensed material may be are in
[access](frameworks-access.md#licensed-material-and-where-it-may-be). Nothing
below prints, logs or uploads anything but ids, sizes, hashes, counts and
statuses. The frameworks pointer, journal and retired rows use the country key
`vn`, as the server's resolver does.

## Bucket and keys

The dump and its sidecars go to their own bucket, `trachuan-frameworks-releases`
(`NoPublicAccess`, the settings of `trachuan-releases`, `prevent_destroy`),
prefix `frameworks/<rel>/`. `trachuan-releases` keeps holding public legal text
only, so no later decision about law dumps can reach a licensed one.

Three principals reach it. The upload group `trachuan-release-upload` may
create, overwrite, inspect and read objects, as for law: multipart uploads need
both create and overwrite
([OCI multipart uploads](https://docs.oracle.com/en-us/iaas/Content/Object/Tasks/usingmultipartuploads.htm)),
and the uploader never overwrites an existing prefix. The group cannot abort a
multipart upload, so this bucket carries the same lifecycle rule as law
([corpus release](corpus-release.md)): `ABORT` for `multipart-uploads` older
than two days. A new user and group, `trachuan-frameworks-verify`, with a
customer secret key, may read it and nothing else; the law verify key cannot
read it, so a leaked law key exposes no licensed dump. The host's dynamic group
may read it. The only other statement lets Object Storage run that lifecycle
rule on the bucket.

## Upload

`scripts/corpus-upload.sh [--dry-run] --repository <owner/name> frameworks <rel>`
takes the run's files from `FRAMEWORKS_WORK_DIR/<rel>/` with the law uploader's
lock, AWS CLI settings, size receipts and no-overwrite rule:

| Object            | Source                                                                   |
| ----------------- | ------------------------------------------------------------------------ |
| `frameworks.dump` | `build/frameworks.dump`                                                  |
| `build.json`      | `build/build.json`, whose SHA-256 the report binds                       |
| `evaluate.json`   | `evaluate/manifest.json`, the evaluate step manifest                     |
| `report.json`     | `evaluate/report.json`                                                   |
| `identity.jsonl`  | `evaluate/identity.jsonl`                                                |
| `changes.jsonl`   | `evaluate/changes.jsonl`                                                 |
| `release.json`    | `release/release.json`, written by `corpus frameworks release-row <rel>` |

`corpus frameworks release-row <rel>` reads `frameworks_<rel>` read-only and
writes `FRAMEWORKS_WORK_DIR/<rel>/release/release.json`: the `release` row
(columns except `singleton`) and the database's extension names and versions as
`extensions`. It reads no workshop state.

Every temporary file the uploader makes (multipart parts, the fetched previous
report, verification output) goes under `FRAMEWORKS_WORK_DIR/<rel>/.upload/`,
mode `0700`, set as `TMPDIR` for every child process and deleted on exit; the
uploader refuses a work directory inside a synced folder, as build does.

The uploader checks a new release (the checks of
[build](frameworks-build.md#gaps-and-signing)): `quality_pass` is true; the
dump's SHA-256 equals the report's `dump_sha256` and `build.json`'s; the SHA-256
of `build.json` equals the report's `build_manifest_sha256`; the report's `rel`
and its `snapshot`, `parse`, `relate`, `chunk` and `embed` recipe hashes equal
the release row's; its `build` recipe hash equals that of `build.json`'s
`recipe` and its `evaluate` hash that of `evaluate.json`'s. Its previous report
must be the active one: the `frameworks-production` manifest, verified with
`oras` and `cosign` as for law, whose report, fetched from the bucket, has the
SHA-256 the report names. With no frameworks manifest published, `previous` must
be null.

## Signing workflow

`.github/workflows/frameworks-release.yml`: `workflow_dispatch` from `main` with
inputs `rel` and `report_sha256`, environment `frameworks-release` (deployments
from `main` only), which holds `FRAMEWORKS_READ_KEY_ID`,
`FRAMEWORKS_READ_KEY_SECRET` and the variable `OCI_S3_ENDPOINT`. The uploader
dispatches with the hash of the report it validated, and the job refuses a
downloaded report with any other hash; the report binds the dump and
`build.json`, so a holder of the upload key cannot swap the objects between
upload and signing. It does not bind `release.json` or `evaluate.json`, so the
job compares the release row's schema version and dense, lexical and retrieval
recipes with the report-bound `build.json` and refuses any difference, and
applies the closed recipe shapes the host verifier also applies. The uploader
and a prior read-only `verify-dump` job check the dump's release row and DDL
with `pg_restore` 18; signing refuses any other dump SHA-256 or schema version.
A forged count or extension version can still be signed, but it never activates:
the host compares counts with the restored database and the extension versions
with the image, and a schema or query hash the server does not support ends in
`waiting`. A workflow of its own gives the kind its own certificate identity and
its own `run_number` sequence. The job:

1. HEADs and downloads the seven objects into `$RUNNER_TEMP` with the law job's
   size bounds and range checks.
2. Repeats the upload checks except the previous one, which here is weaker so
   that a retry and a rollback can be signed: `previous` is null, or names a
   frameworks release whose signed manifest (`frameworks-<rel>`) verifies and
   whose report SHA-256 equals the one named. The host decides whether the
   release may become active (mode, below). Upload and signing also verify the
   [downstream files and predecessor](frameworks-downstream.md#build-signing-and-command).
3. Writes the canonical manifest:

   ```json
   {
     "kind": "trachuan.corpus-release", "version": 1,
     "corpus_kind": "frameworks",
     "repository": "dntmakers/trachuan", "commit": "<workflow commit>",
     "rel": "20261116", "database": "frameworks_20261116",
     "sequence": 3, "previous": null,
     "dump": {"object": "frameworks/20261116/frameworks.dump",
              "sha256": "<64 hex>", "size": 123456789},
     "report": {"sha256": "<64 hex>", "quality_pass": true},
     "build_artifact_sha256": "<SHA-256 of build.json>",
     "schema_version": 1,
     "extensions": {"vector": "<version>", "ltree": "<version>"},
     "recipes": {"dense": {...}, "chunk": {...}, "lexical": {...},
                 "retrieval": {...}},
     "counts": {"versions": 3, "controls": 1612},
     "downstream": {"version": 1, "identity_sha256": "<64 hex>",
                    "changes_sha256": "<64 hex>"}
   }
   ```

   `previous` is the report's previous `rel` or null; `recipes` are the release
   row's recipe objects, unchanged; `counts` are the row's version and control
   counts. The field set is closed, including `downstream`. Both
   `deploy/github/frameworks_manifest.py` and the host's
   `deploy/host/updater/deploy_frameworks_verify.py` require these fields. Test
   both against the same manifest fixture, including refusal when `downstream`
   is missing or malformed.

4. Signs it keyless with `cosign sign-blob --bundle` and pushes `manifest.json`
   and `manifest.sigstore.json` to `ghcr.io/dntmakers/trachuan-corpus-release`,
   tagged `frameworks-<rel>` and `frameworks-production`, each moved only above
   its verified sequence; for `frameworks-<rel>` it refuses before signing.
5. Deletes `$RUNNER_TEMP`'s copies in a step that always runs. It uploads no
   workflow artifact and caches nothing.

The certificate identity is
`https://github.com/dntmakers/trachuan/.github/workflows/frameworks-release.yml@refs/heads/main`.
Dispatching again for the same `rel`, with its report's hash from the signed
manifest, signs a new sequence (a retry); dispatching for an older retained
`rel` is a rollback, as for law. Both keep the original downstream digests and
predecessor under the new signed sequence.

## Host

The updater runs a `frameworks` phase after the law `corpus` phase, under the
same locks, only when the policy has a `frameworks` block (repository, identity
keyed by repository, namespace, bucket, `min_release_floor`). Each phase's
result is its own: a waiting or failed law phase does not skip the frameworks
phase, nor the reverse. `state.json` gains a `frameworks` key with its own
accepted sequence, retained and failed lists. The phase waits, with reason
`release floor`, until the stored [release floor](release-floor.md) is at least
`min_release_floor`, so no updater that ignores frameworks state can run once it
exists.

The phase follows [host activation](corpus-release.md#host-activation) with
these differences:

- **Pull and verify.** Tag `frameworks-production`, the frameworks identity, and
  a verifier with the field list above that refuses any other `corpus_kind`.
  Until a frameworks manifest is accepted, a missing `frameworks-production` tag
  in the shared package is status `current` with "no frameworks release
  published".
- **Mode.** `retained` and `new` as for law, from the frameworks
  [activation record](activation-record.md). `new` requires `previous` to equal
  the active frameworks release; with no `frameworks_release` row it requires
  `previous` null, the first-release bootstrap. Once the row exists, a null
  `previous` is refused for `new`.
- **Compatibility.** `server release-check --kind frameworks` prints
  `{"schema_versions": [...], "retrieval_recipe_versions": [...], "lexical_recipe_versions": [...], "query_recipe_hash": "..."}`;
  the manifest's schema version and recipe versions must be listed and its dense
  recipe's query hash must equal the running embedder's, else status `waiting`.
  Without `--kind` the output stays the law output, byte for byte.
- **Staging.** `/srv/trachuan/data/releases/frameworks-<rel>/`, mode `0700`,
  deleted when activation ends in any state, and by every updater run that holds
  the locks, with or without a `frameworks` block.
- **Logs, restore and smoke.** The steps between creating the database and the
  pointer swap, and what a dump may do, are in
  [frameworks restore](frameworks-release-restore.md).
- **Pointer.** Step 4 swaps `frameworks_release.active_db` from the operation's
  expected value, or inserts the row when there is none (bootstrap), and writes
  the old database to `retired_release` with kind `frameworks`. The law phase
  never writes `frameworks_release`; the frameworks phase never writes
  `corpus_release`.
- **Result.** `/srv/trachuan/state/deploy/release-frameworks.json` (removed,
  with the frameworks prune marker, by an updater whose policy has no block) and
  the log `/var/log/trachuan/release-frameworks.log`; the release-floor wait is
  step `floor`; the metrics timer publishes `release_failed` and
  `release_waiting_age_seconds` with a `kind` dimension, and the alarms fire for
  either kind.

The daily prune handles retired databases of both kinds. Recovery, protection
and the seven-day window are the [activation record](activation-record.md)
rules, per kind; an operation is resumed only by the phase of its kind.

## Schema

One auth migration that an updater unaware of frameworks keeps working with,
since that updater may finish its own run after installing the image:

- `release_journal` and `retired_release` gain `corpus_kind` (`law` or
  `frameworks`) with default `law`, so existing rows and inserts that omit it
  stay law. A check pairs the kind with the database-name prefix. Unique keys
  and conflict targets stay as they are: names are distinct across kinds by
  prefix.
- `frameworks_release` gains the checks of `corpus_release`: country `vn` and an
  `active_db` that is a `frameworks_<rel>` name.
- The updater writes `frameworks_release` as `auth_owner`
  ([the updater and `auth`](corpus-release-activation.md#the-updater-and-auth)).

The new updater's law phase reads only `law` rows; its frameworks phase only
`frameworks` rows.

## Key and flag

The server's frameworks key (cursor and `access_set_version` HMAC,
[results](frameworks-results.md)) is the Vault secret `server_frameworks_key`.
The owner generates it locally, as for `account_keys`, and never prints it:
`openssl rand -base64 32 | tr '+/' '-_' | tr -d '='`. The host mounts it at
`/run/secrets/server_frameworks_key` (owner `65532`, mode `0400`), and
`server.env` sets `SERVER_FRAMEWORKS_KEY_FILE` to that path and
`SERVER_FRAMEWORKS=false`. The server reads the key only when the flag is `true`
or `entitled`. Rotating it invalidates frameworks cursors and access set
versions; clients search again.

A Podman secret exists only after an updater that lists it has reconciled, and a
container gets its mounts when it is created, so the first image to fetch the
secret is not the one that mounts it (order, below). Before activating an image,
the updater requires every secret that image's Quadlet files name to exist as a
Podman secret after its forced reconciliation. A missing one stops the
activation before any container changes: the result is `failed` at step
`secrets` with `secret missing: <name>`, alarmed like a pending secret
replacement; the serving image stays and the next run tries again. An updater
older than A rejects the unknown `server_frameworks_key` in its stored secret
state, so a rollback from A to an older image leaves that updater's secrets
phase failing each run, alarmed, until the host rolls forward; image activation
is unaffected, and once B has raised the floor that rollback is refused.

## Order

1. The owner creates `server_frameworks_key` in Vault and applies OpenTofu: the
   bucket; the frameworks verify user, group and its read statement; the upload
   group's and the host's statements for the bucket; and the secret name in the
   host's Vault read statement. The verify user's key is created and stored in
   the `frameworks-release` environment, with the `OCI_S3_ENDPOINT` variable,
   only after the signing workflow's change declares that environment,
   deployments from `main` only, in `deploy/github/settings.json` and it is
   applied, so no hand-made environment ever holds it.
2. Image A ships the migration, `release-check --kind`, `frameworks-schema`, the
   updater's frameworks phase, and `server_frameworks_key` in the policy's
   secret list and the fetcher's allowlist, and the secret-presence check above.
   Its policy has no `frameworks` block, so the phase does not run; its updater
   keeps a `frameworks` state key it finds, untouched, so a rollback from B to A
   loses nothing. The updater that installs A reconciles nothing new; A's own
   updater fetches the secret.
3. Image B raises the release floor to A's sequence, adds the `frameworks` block
   with `min_release_floor` at or above A's sequence (the policy uses the floor
   already in force, 67, which is above A), and adds the key mount and the
   `server.env` lines with the flag off. A's updater installs it only once the
   secret exists; until then each run fails with `secret missing`.
4. Deploy the first image with the new schema and typed edge support in
   `server frameworks-schema`, `server release-check --kind frameworks` and the
   serving engine, plus the downstream fields in the host verifier. Have
   release-check prove that the typed mapping queries work on restore. Ship the
   matching OpenAPI and web readers. Raise the host release floor to that
   image's sequence and verify it before the first frameworks upload or signing.
   Build can run before the floor changes.
5. Upload and sign the first frameworks release. The host activates it.
6. Host memory is measured with both corpora active: the runbook starts a
   one-off server container from the serving image with the flag on, on loopback
   only and outside ingress, warms both kinds, records its resident memory
   against [host budgets](budgets-host.md) and stops it.
7. The owner's entitlement is created and an image sets
   `SERVER_FRAMEWORKS=entitled`; acceptance runs with an entitled and a
   non-entitled account, and the second sees what the flag off shows. `true`
   follows the licence terms review.

## Proofs

The law proofs of [corpus release](corpus-release.md#proofs) for the kind, plus:
the bootstrap accepted once with no pointer row and refused once a row exists; a
retry and a rollback signed and accepted in the right mode; a law manifest
refused by the frameworks verifier and the reverse; a frameworks activation
failure that leaves law activation, state and pointer untouched, and the
reverse; the phase waiting below `min_release_floor`; an updater from before the
migration completing a law activation against it; a dump carrying a function,
trigger or view outside the schema version refused before restore; the restored
executable objects equal to the image's; SQL a hostile dump could plant (an
extension-member function, a database `search_path`, an extra function, schema,
type or role setting) refused by the check, and no `postgres` session after the
restore starts; the effective log settings seen by each role in a new session
despite a conflicting role-wide setting, a session override and a parameter
grant refused, a server connection with other values discarded, and an induced
error with a marker absent from the PostgreSQL log; an image whose Quadlet names
a missing secret left waiting with the serving image unchanged; the uploader's
and the job's temporary directories empty after success and failure; and no log
line of the uploader, the job or the updater holding anything but ids, sizes,
hashes, counts and statuses.
