# Control frameworks: access

Decision: [ADR 0016](../adr/0016-control-frameworks-corpus.md). This note owns
who may read licensed framework text, the invariant that protects it, and where
licensed material may exist. The corpus kind itself is in
[control frameworks](frameworks.md).

## Classes and entitlements

Every framework version carries `access` from the registry into the release. An
**entitlement** lets one email read licensed text. It is not an OAuth grant
([OAuth](oauth.md)) and not account data: it belongs to the email, so account
deletion leaves it and a later account that verifies the same email holds it
again. Auth database table `framework_entitlement`:

| Column                     | Meaning                                                 |
| -------------------------- | ------------------------------------------------------- |
| `id`                       | key                                                     |
| `email`                    | canonical email ([accounts](accounts.md) parser)        |
| `scope`                    | `*` for every licensed framework, or one framework code |
| `granted_at`, `granted_by` | time and operator name                                  |
| `note`                     | free text, operator only                                |
| `revoked_at`, `revoked_by` | null while live                                         |
| `revoke_reason`            | `operator` or `restore`                                 |

One live row per `(email, scope)`. It applies only to an account whose email is
verified and equals `email`; it may exist before the account does. An account
the operator creates with `server admin account create` counts as verified by
the operator, who also grants entitlements.

`server admin frameworks allow|revoke` writes grants and revocations. Each
change commits with its `framework_entitlement_event` row, which records who,
when and what. Event rows hold no document text. A trigger rejects updates,
deletes and truncation of events. Before cutover, the serving role owns the
tables and can disable the trigger. The proposed
[database role contract](database-roles.md#auth-grants) gives serving read
access to entitlement scopes and protects grants and audit history from that
role. A compromised server can still disclose the content it serves.

After an auth database restore ([backups](backups.md#production-restore)), every
live entitlement is revoked with reason `restore` before traffic resumes,
because the backup may predate a revocation. The operator allows again from the
event history.

## Decision

One function returns the caller's **access set** for a release: the framework
codes whose licensed text the account may read, or `*`. For a framework version:

1. `free`: full.
2. `licensed` and the framework is in the access set: full.
3. Otherwise: reduced.

The function reads entitlements through the store that checks sessions, so a
revocation takes effect within the revocation delay in [web API](web-api.md),
for sessions, personal tokens and OAuth tokens alike. Search, read, mappings and
the web API call it on every request, before any cache lookup and before a
cursor continues; no other path builds a control record. A missing class, an
unknown framework or a store error is reduced; a store error is also reported as
unavailable.

## Rollout

Until the licence terms review
([ADR 0016](../adr/0016-control-frameworks-corpus.md) decision 10) the server
runs with `SERVER_FRAMEWORKS=entitled`. A caller is **entitled** when the
entitlement lookup returns, without error, at least one live entitlement (any
scope) for the verified email of the account; it needs no release. For a caller
who is not, every framework surface behaves exactly as with the flag off: the
framework tools are absent from `tools/list` and from `guide`, a call to one and
`corpus: "frameworks"` on a shared tool fail as they do with the flag off, and
every `/api/v1/frameworks` route answers 404; the website learns this from the
API, as it does today. A store error counts as not entitled and is never cached.
The check runs on every request, after authentication and before any framework
cache or cursor, through the store the access set function reads, so one request
sees one snapshot; no other path decides it. An entitled caller is served as
with `true`. Protocol checks and the admission limits in [budgets](budgets.md)
run before any entitlement read, so a caller who is not entitled cannot load the
auth store faster than the limits allow.

## Reduced record

A reduced control carries: framework code and version, citation, kind, tree
position, trachuan's paraphrased title, status, amendment and lineage links,
mapping edges, and `access: "licensed"` with `text_withheld: true`. It never
carries the publisher's title, body text, notes, tables or any snippet cut from
them. Paraphrased titles are ours (seeded from compliary's `control_title.csv`,
reviewed to keep the standard terms) and are served to everyone. The approved
public fields of a licensed version are exactly: citation, kind, tree position,
our title, status, lineage and mapping edges.

## The invariant

For any caller, changing text the caller may not read, while the approved public
fields stay the same, changes nothing the caller can observe: hits, order,
scores, abstention, counts, cursors, timing class and errors. Every rule below
follows from it, and a synthetic test proves it for search, read, mappings,
cache hits and pagination with callers of different access sets.

- **Candidates are chosen after authorization.** The body index of a version is
  searched only for callers with full access to it. Everyone else reaches that
  version through the public-field index.
- **Ranking statistics are isolated.** Lexical statistics are kept per framework
  version for the body index and separately for the public-field index, so one
  version's body never weights another's score.
- **Dense search is an exact scan** over the vectors the caller may use; no
  shared approximate graph.
- **Caches are partitioned** by release and the complete access set, for every
  cache that holds authorization-dependent data (response, candidate, read item
  and document caches); the per-version index partitions a release loads for
  every version when it opens are not such a cache
  ([results](frameworks-results.md#format)).
- **Framework responses are `no-store`**, API and HTML, and are excluded from
  the Nitro and CDN public caches.
- Citation lookups (`PCI DSS 8.3.1`) resolve for everyone through public fields.
- **Diagnostics and counts obey it too.** For a version the caller may not read,
  `quality_gaps`, `corpus_status` and every count are built only from the
  approved public fields (controls, edges, lineage). A gap that depends on text
  (parsing, OCR flags, completeness) is shown only to callers who may read that
  version.

## Licensed material and where it may be

Licensed material is a source file of a `licensed` version and everything
derived from its text: extracted and OCR text, check results, reviewer readings,
chunks, embeddings, indexes and dumps. It may exist only in:

| Place                                                                                                                                         | Why                                                                                                                                           |
| --------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `FRAMEWORKS_SOURCE_DIR` and `FRAMEWORKS_WORK_DIR` on a local disk of the MacBook, never under a third-party sync folder                       | sources and run artifacts ([build](frameworks-build.md))                                                                                      |
| The MacBook's PostgreSQL instance on its internal disk, holding `frameworks_<rel>` and `frameworks_<rel>_eval` (tables, WAL, temporary files) | the release while it is built and evaluated                                                                                                   |
| Memory of the build command, its parsers, the evaluator and the document embedder on the MacBook                                              | during a run; temporary files go under `FRAMEWORKS_WORK_DIR`, core dumps are off                                                              |
| The private releases bucket `trachuan-frameworks-releases` ([release](frameworks-release.md#bucket-and-keys))                                 | the dump                                                                                                                                      |
| The signing runner, for the length of one job                                                                                                 | hash check; nothing persisted                                                                                                                 |
| The host's release database and its backups ([deployment](deployment.md#backups))                                                             | serving                                                                                                                                       |
| Host staging `/srv/trachuan/data/releases/<kind>-<rel>/`                                                                                      | the dump during activation; owner-only, deleted when activation ends                                                                          |
| The server process's memory                                                                                                                   | indexes and partitioned caches; never written to disk                                                                                         |
| The OCR and cross-check providers, for scans only                                                                                             | see [scans](frameworks.md#scans)                                                                                                              |
| The owner's own backups of the MacBook                                                                                                        | internal use of the owner's licensed files                                                                                                    |
| The model providers of the coding agents run on the MacBook (Anthropic, OpenAI), until the licence terms review                               | parser acceptance and title drafting; OpenAI alone for OCR checks of registered scans under the [agent terms record](frameworks-ocr-terms.md) |
| Those coding agents' local session logs and tool output on the MacBook's internal disk, until the licence terms review                        | parser acceptance and title drafting; deleted with the session, never synced or committed                                                     |

The
[agent OCR runtime](frameworks-ocr-agent-runtime.md#outer-sandbox-and-private-output)
keeps Codex streams and temporary files under `FRAMEWORKS_WORK_DIR`.

Backups are encrypted at rest by Object Storage with Oracle-managed keys, and
anyone who can read the backup bucket can read them, so licensed rows carry the
risk already accepted for account data.

Third-party sync services are not a place:
[build](frameworks-build.md#runs-resume-and-failure) refuses a source or work
directory inside a synced folder. It is never in this repository's Git, CI logs
or artifacts, public buckets, log lines, operational metrics, quality gap
details, error reports, cache keys or PR text. The frameworks evaluation report
and the licensed cohort's floors ([evaluation](frameworks-evaluation.md)) are
licensed derivatives and stay in the places above: the work directory, the
source directory and the private releases bucket. The public integrity fields of
the signed manifest (`dump` SHA-256 and size, `report` SHA-256,
`build_artifact_sha256`) let readers verify releases and refuse replays. The
SHA-256 and byte size of each source file in `sources/frameworks.yaml` let the
reader refuse an unregistered file. The edition's total page count and byte size
are approved public edition metadata. A text-layer yes/no may be published as a
source format fact. Keep rendered-image and text hashes, character counts,
per-page OCR results, verdicts and other OCR outcomes private. The number of
controls of a version is an approved public fact, served to every caller
([results](frameworks-results.md#diagnostics-and-counts)), and the registry
holds it for every version. Beyond these and the approved public fields of the
[reduced record](#reduced-record) (with counts of them, such as mapping edges,
that [results](frameworks-results.md#diagnostics-and-counts) serves), no value
derived from a licensed file is published. In Git, the registry holds no
character counts, no counts by kind or section, no tree shape and no titles
taken from a licensed file. Machine OCR evidence for licensed scans is written
under `FRAMEWORKS_WORK_DIR/ocr/`, where it can be reproduced. Reviewer readings
of licensed text (OCR waivers) are knowledge and are versioned in the private
repository, in `FRAMEWORKS_SOURCE_DIR/trachuan/ocr-waivers.yaml`, a non-source
path the reader ignores as a source; the owner commits them and no worker writes
there. A build reads both only through its snapshot. Tests and fixtures use
invented frameworks.
