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

`server admin frameworks allow|revoke` and the approved
[admin portal](admin-portal.md) write grants and revocations. Each change
commits with its `framework_entitlement_event` row, which records who, when and
what. Event rows hold no document text. A trigger rejects updates, deletes and
truncation of events. Before role cutover, the serving role owns the tables and
can disable the trigger. The
[database role contract](database-roles.md#auth-grants) keeps CLI ownership with
`auth_owner`, runtime scope reads with `auth_runtime`, and portal writes on a
separate `auth_admin_portal` pool. No portal query reads or writes `note`. With
portal enabled in `serve`, a compromised process can change grants and append
false events through that pool, but cannot rewrite existing history after
cutover. It can still disclose served content.

After an auth database restore ([backups](backups.md#production-restore)), every
live entitlement is revoked with reason `restore` before traffic resumes,
because the backup may predate a revocation. The operator allows again from the
event history.

## Portal store

Add `apps/server/sql/framework_entitlement_portal.sql` and store wrappers in
`apps/server/internal/store/framework_entitlement_portal.go`; regenerate sqlc
output, never edit generated files. The existing CLI queries
`InsertFrameworkAllowance`, `ApplyFrameworkRevocation`,
`ListFrameworkEntitlements` and their wrappers remain unchanged, including CLI
`-notes`. The portal uses only its own small pool and the query projections
below. Share `accountemail.Parse`, `ParseFrameworkScope`, canonical validation
and conflict errors; never select the full generated entitlement model.

Portal live-row shape: `id`, `email`, `scope`, `granted_at`, `granted_by`.
Revocation returns only the ID; anchor lookup returns email/scope even when the
row is revoked. Event shape: `id`, `entitlement_id`, `occurred_at`, `actor`,
`action`, `email`, `scope`, `reason`. Every SELECT and RETURNING enumerates its
columns, excluding `note`. New rows and events omit `note`, using the existing
empty default. No schema change, backfill, account join, framework-release
lookup or authorization cache is needed. A code may be allowed before its first
release.

| Query and wrapper                                                     | Contract                                                                                                                                                                                                                                                                                    |
| --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `InsertPortalFrameworkAllowance` / `AllowPortalFrameworkEntitlement`  | Inputs canonical email, valid scope and verified actor. One data-modifying CTE inserts `(email, scope, granted_by)` and an `allow` event with row ID, grant time and actor, with no reason. Return the portal row. Map only `framework_entitlement_live_idx` uniqueness to duplicate allow. |
| `ApplyPortalFrameworkRevocation` / `RevokePortalFrameworkEntitlement` | Inputs token-bound expected immutable ID and verified actor. UPDATE matches that ID and `revoked_at IS NULL`, sets revocation time/actor and reason `operator`, then inserts its event in the same statement. No match means stale conflict, with no event.                                 |
| `GetPortalFrameworkLiveEntry`                                         | Resolve a live positive ID for revoke confirmation; missing/revoked means conflict. Anchor lookup is a separate query below.                                                                                                                                                                |
| `ReadPortalFrameworkEntitlements`                                     | Live rows ordered by `(email, scope)`, strict tuple greater than anchor pair when present, LIMIT 51. Resolve anchor by ID even after revocation. The existing partial unique index makes the pair unique among live rows.                                                                   |
| `ReadPortalFrameworkOtherScopes`                                      | Inputs canonical row email and excluded ID; return only other live scopes in scope order, LIMIT 51. Show at most 50 and an explicit overflow warning, without querying account state.                                                                                                       |
| `ReadPortalFrameworkEvents`                                           | Optional validated `action`, `reason`, `scope`, `entry` filters combined with AND; `id < before` when present, `id DESC`, LIMIT 51. `entry` means `entitlement_id`. No email filter.                                                                                                        |
| `PortalLatestFrameworkEntitlementEvent`                               | Return only action and reason from highest event ID, at most one row, to distinguish an empty live list after restore; no text or account lookup.                                                                                                                                           |
| `PortalReady`                                                         | Enumerate every granted portal row/event projection column from both tables with `WHERE false`; return zero rows. Schema, type or privilege errors fail admin readiness; never query `goose_db_version`.                                                                                    |
| `PortalLastFrameworkEntitlementPageAnchor`                            | Among live rows ordered `(email DESC, scope DESC)`, return only the ID at OFFSET 50 LIMIT 1, the anchor before the final 50. No row means use the first page. Used only when a validated later page is empty.                                                                               |

The delivered store baseline uses the names above; its owner completes the new
helpers and bounded overlap within the same ownership before acceptance.
`GetPortalFrameworkAnchor` resolves email/scope by immutable ID even when
revoked; missing is invalid. Use it for list paging and to validate `after` at
revoke GET. Bind that anchor in the form payload and reject changes before POST
mutation. `HasLivePortalFrameworkScope` checks canonical `(email, *)` before
rendering all-scope confirmation; final insert uniqueness still resolves races.
No new helper reads notes or account state. Regenerate `querier.go` with SQL.

The unique live-pair index arbitrates concurrent allows. Atomic mutation/event
statements roll back together on event failure. A revoke cannot act on a later
re-allow under a new ID, even if email and scope match. Use parameterized SQL,
context deadlines and bounded pages. Load revoke target and overlap scopes in
one read-only repeatable-read transaction; they are advisory UI state, and POST
still checks the expected ID in SQL. Read empty-list state and latest event in
one such snapshot too. A database error yields unavailable, never an empty
success. If a validated later page has no live rows, resolve its final-page
anchor in that snapshot and 303 there, preserving only a valid notice; omit
`after` when 50 or fewer rows remain. An empty first page renders the true empty
state. Each follow-up rechecks current state, with no unbounded redirect loop
inside one request.

Test the real `auth_admin_portal` role, with notes populated by the CLI owner:
portal projections omit notes and direct note reads/writes, account reads, event
rewrites, DDL and sequence calls fail. Test CLI notes unchanged, atomic events
and rollback, duplicate races, stale revoke after re-allow, concurrent restore
fencing, revoked anchors, equal re-allowed pairs, first/next paging, every
filter and overlap. Prove zero-row readiness without Goose privileges and empty
later-page recovery after revoking its final row. Existing event primary key and
`framework_entitlement_event_entitlement_idx` support descending history and
entry reads; filters remain bounded by LIMIT and the database deadline.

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
public fields of a licensed version are exactly: its release date from the
registry and its lineage, and per control the citation, kind, tree position, our
title, status, lineage and mapping edges.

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

| Place                                                                                                                                          | Why                                                                                                                                           |
| ---------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `FRAMEWORKS_SOURCE_DIR` and `FRAMEWORKS_WORK_DIR` on a local disk of the MacBook, never under a third-party sync folder                        | sources and run artifacts ([build](frameworks-build.md))                                                                                      |
| The MacBook's PostgreSQL instance on its internal disk, holding `frameworks_<rel>` and `frameworks_<rel>_eval` (tables, WAL, temporary files)  | the release while it is built and evaluated                                                                                                   |
| Memory of the build command, its parsers, the evaluator and the document embedder on the MacBook                                               | during a run; temporary files go under `FRAMEWORKS_WORK_DIR`, core dumps are off                                                              |
| The private releases bucket `trachuan-frameworks-releases` ([release](frameworks-release.md#bucket-and-keys))                                  | the dump                                                                                                                                      |
| The signing runner, for the length of one job                                                                                                  | hash check; nothing persisted                                                                                                                 |
| The host's release database and its backups ([deployment](deployment.md#backups))                                                              | serving                                                                                                                                       |
| Host staging `/srv/trachuan/data/releases/<kind>-<rel>/`                                                                                       | the dump during activation; owner-only, deleted when activation ends                                                                          |
| The server process's memory                                                                                                                    | indexes and partitioned caches; never written to disk                                                                                         |
| The OCR and cross-check providers, for scans only                                                                                              | see [scans](frameworks.md#scans)                                                                                                              |
| The owner's own backups of the MacBook                                                                                                         | internal use of the owner's licensed files                                                                                                    |
| The model providers of the coding agents run on the MacBook (Anthropic, OpenAI and Google through Antigravity), until the licence terms review | parser acceptance, title drafting, [OCR checks](frameworks-ocr-agent.md) and [corrections](frameworks-ocr-corrections.md) of registered scans |
| Those coding agents' local session logs and tool output on the MacBook's internal disk, until the licence terms review                         | the same approved uses, with logs and output deleted with the session, never synced or committed                                              |

Backups are encrypted at rest by Object Storage with Oracle-managed keys, and
anyone who can read the backup bucket can read them, so licensed rows carry the
risk already accepted for account data.

Third-party sync services are not a place:
[build](frameworks-build.md#runs-resume-and-failure) refuses a source or work
directory inside a synced folder. It is never in this repository's Git, CI logs
or artifacts, public buckets, log lines, operational metrics, quality gap
details, error reports, cache keys or PR text. The frameworks evaluation report
and the licensed case set's floors ([evaluation](frameworks-evaluation.md)) are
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
under `FRAMEWORKS_WORK_DIR/ocr/`, where it can be reproduced. The owner versions
reviewer readings and OCR parser approvals in the private repository at
`FRAMEWORKS_SOURCE_DIR/trachuan/ocr-waivers.yaml` and
`FRAMEWORKS_SOURCE_DIR/trachuan/ocr-approvals.yaml`. Only the owner writes these
private inputs, which sit outside the registry source list. A build reads OCR
evidence, waivers and approvals through its snapshot. Tests and fixtures use
invented frameworks.
