# Ingress recovery wire format

Draft version-1 encoding for the approved
[state machine](ingress-recovery-ownership.md). This note owns fields and bytes,
not new capabilities. [Bootstrap](ingress-recovery-bootstrap.md) owns operator
proof/repair; [proofs](ingress-recovery-proofs.md) own behavioral acceptance.
[Replay](ingress-recovery-replay.md) pins closure, policy exceptions, secret
replay and commit checks; [election](ingress-recovery-election.md) owns startup.
[Committed authority](ingress-recovery-authority.md) owns pending policy and
[compensation](ingress-recovery-compensation.md) the cancelled activate;
retained work never grants replay authority. The private codec runs only in the
root updater; the gate decodes only the three election records: the permit below
and the
[selection and boot election](ingress-recovery-election.md#election-records)
records. [Packaging](ingress-recovery-packaging.md) owns code placement and
rollout.

## Encoding and primitive types

Every record is closed: every listed field is required, no others are accepted,
and null is legal only where written. Reject duplicate keys, invalid UTF-8,
booleans as integers, floats, nonfinite numbers, unknown discriminants,
truncation and excess depth. Maximum depth is 16; inspect byte bounds before
JSON. Field rows use schema notation: `T?` means null or T, never omission;
`enum(a,b)` means exactly one of those string literals.

`C(x)` is UTF-8 JSON with sorted keys, no insignificant whitespace and
`ensure_ascii=false`; `D(x)=SHA256(C(x))`. Persist `C(record)` plus one LF.
References hash exact file bytes, including LF where present. Read valid
noncanonical input; mutable ledger saves canonicalize it. Canonicalizing an
immutable artifact creates a new hash/name, never rewrites its old object. CAS
hashes the actual bytes read.

| Type       | Exact wire value                                                                                                                                                                                 |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `H`        | 64 lowercase hex characters; digest or 256-bit nonce as its field states. Nonces are fresh random bytes, never derived from a release/name.                                                      |
| `I128`     | 32 lowercase hex characters; normalized boot or systemd InvocationID.                                                                                                                            |
| `U64`      | Decimal string, `0` or nonzero digit followed by digits, value at most 18446744073709551615. Avoid JSON integer precision loss.                                                                  |
| `N`        | JSON integer 0..16777216, excluding booleans. Narrower limits below override it.                                                                                                                 |
| `Ref`      | `{sha256:H,bytes:N}`; positive bytes; fixed object store file named by sha256. No path, URL, executable or module field.                                                                         |
| `RawRef`   | Same fields/bounds as Ref, but zero bytes allowed only for inventory raw ledger/opaque members. Empty bytes require SHA256(empty). Never a normal payload, JSON record, pin or absence sentinel. |
| `SavedRef` | `{kind:enum(verification,refusal,provisioning,inventory,payload),value:Ref}`; retain traversal role is explicit, never guessed from JSON shape.                                                  |
| `Pin`      | `{id:H,dev:U64,ino:U64,uid:0,mode:420,bytes:N,sha256:H}`; inode and bytes positive, bytes at most 16384. `id` is the protected hard-link basename, not a content hash.                           |
| `Process`  | `{pid:N,start_ticks:U64}`; PID 1..2147483647. This PID limit overrides `N`'s default upper bound.                                                                                                |

Objects live under `/var/lib/trachuan-deploy/ingress-objects/<sha256>`; pins
under the core's protected pin directory as `<id>`. Parents are root-owned,
non-symlink directories, not group/other writable; private directories are
`0700`. Objects are regular root `0600`, pins root `0644`. Trusted record paths
remain fixed by their owning designs. A missing regular file is distinct from
unsafe type, bad permissions, corruption, unreadable state or a missing
ancestor. Only a no-follow open returning ENOENT under validated ancestors is
absent. Other failures never select legacy/default/empty state. Absence is legal
only for an optional ledger or explicitly nullable before value. A referenced
object or pin missing by ENOENT is broken evidence, never an absent/default
record.

## Ledger state

`Ledger={version:1,state:State,wal:WAL?}` is at most 16384 bytes including LF.
`State` has exactly these fields. Array limits apply before traversal.

| Field                       | Type                                                                                                                                                                                                                                                                                         |
| --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `generation`, `transaction` | `H` nonces.                                                                                                                                                                                                                                                                                  |
| `owner`                     | `steady`, `activation`, `public-secret`, `contract-refusal`, `bootstrap`, `unowned`.                                                                                                                                                                                                         |
| `phase`                     | `held`, `verified`, `open-pending`, `opening`, `open`, `blocked`. The core's effective `clearing` phase is encoded by non-null clear WAL, not a stable successor string.                                                                                                                     |
| `release`                   | `automatic`, `operator`, `forbidden`. Unowned is forbidden; bootstrap is operator. Only verified takeover and explicit admitted activate transfer may increase policy, under the replay note's exact proofs; all other successors preserve/tighten it.                                       |
| `episode`                   | `{id:H,attempts:N,known:boolean}`; attempts 0..3. Unknown history charges attempts=3 and forbids reserve; corrupt-ledger repair initially stays blocked.                                                                                                                                     |
| `stability`                 | null, or `{kind:"observed",boot:I128,invocation:I128,first_ms:U64}`, or `{kind:"stable",boot:I128,invocation:I128,first_ms:U64,last_ms:U64}`. Stable separation is at least 300000 monotonic ms in that boot. Null in every phase other than `open`; `transfer.route=activate` preserves it. |
| `holds`                     | `{kind:"none"}`, `{kind:"held",marker:Pin,canonical:Pin}`, or `{kind:"cleared",marker:Pin,canonical:Pin,clearing:Pin}`. Held/clearing marker bytes are the core's exact constants. Cleared retains witnesses through admission.                                                              |
| `verification`, `refusal`   | null or `Ref` to the corresponding typed object below.                                                                                                                                                                                                                                       |
| `admission`                 | null or `Admission` below.                                                                                                                                                                                                                                                                   |
| `roots`                     | Sorted unique array of 0..8 `H` work-root hashes; no parent chain. Pending activate keeps state.roots empty but retains its one transient mode step through WAL; it is not stable open or committed automatic authority.                                                                     |
| `blocked`                   | null, `manual`, `budget`, `evidence`, `capacity`, `quarantine`. Non-null exactly in blocked phase.                                                                                                                                                                                           |

Stable held/verified requires held pins; clearing is effective while clear WAL
exists. Open-pending requires cleared pins, reserved admission and spent
attempt. Opening requires reserved/bound admission and cleared pins; open
requires an admitted invocation, verification, cleared/none pins and no
unresolved roots. Admission attempt must equal the episode's spent count. Only
`admit`/`health` drop consumed pins to `none`; held bootstrap cannot. Blocked
unowned/manual may have no pins because generic clear grants no reacquisition
permission. Fields alone never authorize clear, takeover, retry or startup; core
reducer guards apply.

## Evidence objects and runtime admission

Every standalone evidence object carries `version:1`, bounded to 16384 bytes.
`SecretFiles={public:Ref?,portal:Ref?,connector:Ref?}` references exact
partition snapshots in their selected authoritative
[legacy/v2 schema](backups-encryption-runtime.md#reconciled-secret-state). No
copied name/version map or guessed OCID is added to this envelope.
`Gate={manifest:H,bundle:H,contracts:Ref,floor:U64}` binds independently
validated release/selection inputs. Floor is positive; selected ingress v1
always has a covering effective receipt and enforces its confirmed baselines.
Before a `unit` or `install` effect runs any command, the executor proves its
gate against local evidence: `manifest` and `bundle` equal the manifest hash and
host bundle SHA-256 of the retained release named by `manifest`, for `unit` and
`install` alike; that release's sequence is at least `floor`; and the live
`contracts.json` bytes have exactly the size and SHA-256 of `contracts`. A
`unit` gate also names `state.active`, `journal.target` or `journal.previous`,
and its `bundle` equals `state.installed_bundle` unless an earlier `install`
effect of the same root carries the same gate, since the closed installer never
writes `state.json`. Two releases sharing one host bundle stay distinct by
`manifest`. Any mismatch, a missing receipt or a retained release that is
missing or fails its checks is an
[evidence outcome](ingress-recovery-executor.md#outcomes-when-live-state-disagrees).

| Object         | Required fields besides `version`                                                                                                                                                                                                                                                            |
| -------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Verification` | `nonce:H,generation:H,transaction:H,purpose:enum(secrets,bootstrap,journal,steady),holds:H,state:Ref,gate:Gate,mode:enum(verify,activate),secrets:SecretFiles,provisioning:Ref?,refusal:Ref?,caddyfile:H,quadlet:H,generated:H,boot:I128,history:enum(preserved,new-baseline),journal:Ref?`. |
| `Refusal`      | `category:enum(contract,secret,unit,loopback,edge,assertion),state:Input,contracts:Input,manifest:H?,floor:U64,secrets:SecretFiles,attempt:H?`. Its object hash is the refusal fingerprint.                                                                                                  |
| `Provisioning` | `candidate:H,secrets:Ref,shell:H,sql:H,hba:H`. `secrets` is the portal snapshot; the three hashes identify signed provisioning inputs.                                                                                                                                                       |

`Input` is exactly `{kind:"absent"}`, `{kind:"bytes",value:Ref}`, or
`{kind:"unreadable",reason:enum(unsafe,denied,io,oversize,corrupt),fingerprint:H}`.
For bounded readable corruption, fingerprint hashes exact raw bytes, including
empty; other unreadable cases use `D(null)` if lstat metadata is unavailable or
`D({dev:U64,ino:U64,uid:integer,mode:integer})` with UID 0..4294967295 and full
st_mode 0..65535. It is diagnostic input, not descriptor ownership proof.

Verification hashes bind authoritative bytes: state/journal and
[contract receipt](release-contracts.md#one-selector-and-durable-receipts)
retain their schemas/bounds; manifest/bundle validation remains the release
verifier's. `holds=D(holds-at-verification)`; `caddyfile`, `quadlet`,
`generated` hash exact verified config/rendered/generator bytes. Positive
loaded-manager checks remain owned by bootstrap. Rebind proof to a new
generation only through takeover/journal transfer, per the
[generation rule](ingress-recovery-authority.md#generation-rule).
Bootstrap/new-baseline source proofs authorize at most operator; unowned stays
forbidden until explicit takeover. Activate mints a fresh steady / activate /
preserved proof for the now-present unchanged state; old proof remains
historical. No ordinary rebind changes purpose/history to relax policy.

`Authority` is `{kind:"automatic"}` or `{kind:"resume",verification:H}`; the
latter names the current verification nonce for reserved/bound admission.
Admitted bindings retain their historical resume nonce without granting another
start. `Admission` is a closed tagged union; attempts are 1..3:

| `kind`     | Remaining fields                                                                                                                         |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `reserved` | `boot:I128,attempt:N,authority:Authority,controller:Process,scope:Scope`                                                                 |
| `bound`    | `boot:I128,attempt:N,authority:Authority,job:N,invocation:I128,gate:Process,controller:Process,issued_ms:U64,expires_ms:U64,scope:Scope` |
| `admitted` | `boot:I128,attempt:N,authority:Authority,invocation:I128,scope:Scope`                                                                    |

`Scope` is `public` or `all-clear`, derived by the reducer, never caller-chosen.
Scoped automatic activation/secret release uses public deploy/restore gates;
steady recovery and explicit resume use all-clear, including private/operator
markers. The rootless gate uses this projection without reading private
evidence. Job is 1..4294967295. Times use current-boot monotonic ms with
`issued_ms <= expires_ms <= issued_ms+5000`, without U64 overflow. No guessed
InvocationID is a reserved placeholder; bound/admitted IDs are nonzero. The
permit is `{version:1,generation:H,transaction:H,binding:Admission}` with a
bound binding only, root `0644`, at most 4096 bytes, at fixed path
`/run/trachuan-ingress/caddy-permit.json`. Publish only after bind WAL commits.
It is not a GC root or durable authority; never recreate it on decoder load.

## WAL and effect unions

Ledger `state` is the intended successor once intent is durable. Non-null WAL
conveys no stable verification/admission grant. Every new operation first
revokes runtime permission. `before` hashes actual prior ledger bytes; null
means true absence under validated ancestors and independent initialization
authority. Readable corruption uses its raw-byte hash.
Unreadable/unquarantinable originals cannot be replaced through this encoding.
This identifier is not a parent artifact. It remains fixed through cursor
updates; each checkpoint CAS also compares the latest complete bytes read under
lock, not that historical hash.

`WAL={id:H,kind:Kind,before:H?,after:H,prior_release:Release,detail:Detail,steps:[Step],next:N,retain:{roots:[H],objects:[SavedRef],pins:[Pin]}}`.
Release is the state field's closed enum. Prior_release carries the last
committed frontier through pending supersession; effective policy is its
stricter meet with intended state.release. Only null WAL commits an increase,
per authority rules. `after=D(state)`. Steps have 0..16 entries, next 0..length;
retain limits are 8 roots, 64 saved objects and eight pins; sorted/unique by
root hash, saved `(kind,value.sha256)` and pin ID. Validate predecessor/guards
before intent; replay checks successor digest and before/after effects through
the shared closure and replay table. Cursor position never removes live
references. Advance next only after required live checks, including when after
bytes already exist. Unexpected state blocks. Commit `wal:null` only after all
effects/live guards. Retain every removed reference needed by the complete prior
closure; supersession uses that same closure, not a separate union of selected
fields.

| `kind`      | Exact `detail` fields and allowed operation                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| ----------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `close`     | `{cause:enum(assertion,failure,steady)}`, or `{cause:"enablement",claim:H}` only for the [enablement exception](ingress-recovery-authority.md#enablement-owned-first-initialization); fresh generation and complete inherited roots/policy/budget; target `held`, or `blocked` with `holds.kind` `held` when setting `budget`, `evidence`, `capacity` or, only for a [failed pending intent](ingress-recovery-replay.md#intent-publication-and-commit-checks), `manual`, or preserving an existing blocked reason across supersession, so a hold assertion never clears a blocker.                                                                                     |
| `verify`    | `{purpose:enum(secrets,bootstrap,journal,steady)}`; verified after exact work and positive checks.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `reserve`   | `{authority:Authority}`; increment attempt before clear/start; admission becomes reserved.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `clear`     | `{kind:"owned"}` or `{kind:"manual"}`; owned produces open-pending; manual produces unowned/forbidden blocked.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `launch`    | `{}`; opening with reserved admission; only its live controller may submit one asynchronous StartUnit after commit. A new process never replays that submission for free.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `bind`      | `{}`; opening with manager-returned bound admission, no file/work steps.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `admit`     | `{}`; HTTPS/live checks produce provisional open; no file/work steps.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `transfer`  | `{route:enum(recovery,rollback,fix-forward,takeover,activate),source:Ref,target:Ref,verification:Ref?}`; recovery, rollback and fix-forward contain exactly one `file` effect on alias `state` with before==source and after==target, source equals the source proof state when the source has a verification, and a proof landing in verified names target as its state; verification is null only when recovery, rollback or fix-forward lands in `held` with null state verification, and required otherwise; takeover and activate require source==target==the referenced Verification.state; activate also mints the fresh successor proof in state.verification. |
| `health`    | `{}`; same boot/invocation observation or stability completion; no steps.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `retry`     | `{}`; explicit conditional root retry, new budget, unchanged release policy; no steps.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `discharge` | `{roots:[H]}`; only roots [accounted for](ingress-recovery-discharge.md#accounting-for-a-retained-root), whole alias groups; retain removed roots until commit; no steps.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `repair`    | `{action:enum(quarantine,reconcile,diagnose,signed-install)}`; companion's closed repair only, never an opening grant.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |

`Step` is exactly one of these objects:

| `kind`        | Remaining fields                                                                                                     |
| ------------- | -------------------------------------------------------------------------------------------------------------------- |
| `link-hold`   | `target:enum(marker,canonical),before:Pin?,after:Pin`                                                                |
| `unlink-hold` | `target:enum(marker,canonical),before:Pin`                                                                           |
| `work`        | `root:H,effect:N`; index 0..15 into a reachable work manifest.                                                       |
| `quarantine`  | `root:H`; references a quarantine manifest and only checks derived protected aliases, all staged before publication. |

Close links held marker before canonical, without unlinking canonical. Clear's
order is link clearing marker, unlink canonical, unlink clearing marker. Journal
transfer writes its exact successor state through work before linking held
marker/canonical; takeover keeps the exact pins. Activate uses only its verified
mode-file work, with no hold links/unlinks. If superseded before commit, retain
it only for accounting and schedule the fixed inverse toward verify; root
reachability is never an execution queue. Verify and closed repair execute fixed
ordered work/quarantine steps. Reserve, launch, bind, admit, health, retry and
discharge have no steps. Partial legacy observations occur only in step before
values. No caller chooses other paths/order. Conservative bounded edge stop is
an idempotent close post-action outside the short lock, granting no
state/clear/start permission ([edge closure](ingress-recovery-closure.md)).
Unchanged-refusal observations create no WAL or new generation.

A root is `{version:1,kind:"work",effects:[Effect]}`, with 1..16 effects, or
`{version:1,kind:"quarantine",inventory:Ref}`. Root files are at most 16384
bytes. Effects are closed, ordered and idempotent under their owning contracts:

| `kind`    | Remaining fields                                                                            |
| --------- | ------------------------------------------------------------------------------------------- |
| `file`    | `target:Alias,before:Ref?,after:Ref`                                                        |
| `secrets` | `partition:enum(public,portal,connector),before:Ref?,pending:Ref,after:Ref`                 |
| `unit`    | `action:enum(reset-caddy,reload-manager),gate:Gate`                                         |
| `install` | `gate:Gate`; the signed [closed installer](ingress-recovery-packaging.md#closed-installer). |

Aliases are only `state`, `contracts`, `public-secrets`, `portal-secrets`,
`connector-secrets`, `deploy-mode`; paths and modes are in the
[executor alias table](ingress-recovery-executor.md#file-effect-aliases).
Secrets invokes the fixed complete reconciliation, provisioning and
consumer-proof protocol, never a stored command or plaintext payload. Secret
before/pending/after replay and live checks use the replay note's mandatory
table, including existing after bytes and duplicate effects. Quarantine is not
ordinary work; reconciliation uses the explicit root repair action.

`Inventory={version:1,nonce:H,ledger:RawRef,objects:[RawRef],pins:[Pin]}` is at
most 65536 bytes, at most 256 objects and 256 pins, sorted/unique. It flattens
all preserved artifacts and older quarantines; lists are opaque retention
members, not executable child roots. Aliases derive only as
`quarantine/<nonce>/objects/<sha256>` and `quarantine/<nonce>/pins/<id>` under
the protected stores. No source/destination path field is accepted. Excess
inventory remains closed, never truncated. Inventory member lookup uses its
nonce namespace; ordinary refs/pins use the active stores. Quarantined pins are
retention data, never authority for the current marker/canonical names.

## Descriptor verification, publication and GC

Serialize writers with the short holds lock. Open protected parents and both
authorized marker/canonical name and pin via validated dirfds with no-follow/
nonblocking opens. Verify regular fstat identity, owner, mode and bounded bytes
through those descriptors; compare dev/inode on the same filesystem and expected
digest/size. Never reopen a verified name. The protected hard link exists
independently of that name; require at least two links while the name exists.
Recheck descriptor metadata after reading. lstat alone is not proof; unexpected
replacement fails closed.

Fsync every staged object/pin and parent before intent. Fsync every hold
publication/removal directory, target write and ledger successor. Use root temp
files, atomic rename and parent sync as the existing
[atomic writer](../../deploy/host/updater/deploy_io.py) does. A decoder never
performs effects, resolves absence to defaults or starts recovery itself.

Supersession, discharge, GC and release retention call the same total
`live_refs` traversal in the replay note. It includes state.holds with null WAL,
all state/retain/detail/step roots, both sides of every file effect and secret
before/pending/after, regardless of cursor. Typed saved refs preserve traversal
roles. Enforce full closure bounds before effects. Invalid closure aborts GC;
emergency fencing preserves the old ledger/references rather than truncating.

## Literal fixtures and complete branch coverage

Canonical synthetic valid blocked recovery record, granting no admission:

```text
{"state":{"admission":null,"blocked":"manual","episode":{"attempts":0,"id":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","known":true},"generation":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","holds":{"kind":"none"},"owner":"unowned","phase":"blocked","refusal":null,"release":"forbidden","roots":[],"stability":null,"transaction":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","verification":null},"version":1,"wal":null}
```

Minimal invalid recovery record: null is not a `State`.

```text
{"state":null,"version":1,"wal":null}
```

Complete shape/cross-record coverage is in the
[wire fixture checklist](ingress-recovery-proofs.md#wire-fixture-coverage).
Structural round trips never replace live semantic/systemd/host proofs.
