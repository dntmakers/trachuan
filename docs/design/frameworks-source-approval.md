# Approve direct mapping sources per file

Proposed extension of
[public edge inputs](frameworks-links.md#public-edge-inputs). A source file's
direct mapping approval is separate from its framework version's text access.
One mapping workbook may lose approval while the selected catalog or a workbook
for a different named target profile of the same free edition keeps its
approval. There is one OLIR workbook per `(owner edition, source name)`.

## Registry contract

Add top-level `version: 2` to `sources/frameworks.yaml`. Absence of `version`
means the historical registry shape. Reader rollout accepts both shapes while
new runs still default to version 1 with relate recipe 6. The later cutover
requires version 2 with recipe 7 for new runs; unknown versions always fail.
Version 2 adds one field to `registry.File`:

```yaml
version: 2
frameworks:
  - files:
      - path: example/catalog.json
        sha256: <registered source digest>
        size: 123
        role: catalog
        format: oscal-json
        direct_mapping: approved
```

This is a field fragment, not a complete registry. `direct_mapping` is exactly
`approved` or `reviewed`. It is mandatory on every direct-capable registered
file and forbidden on other files. Direct-capable means the selected OSCAL or
CSF catalog, or an XLSX mapping workbook with parser `nist-olir`, using the
existing closed profiles. An unselected catalog cannot supply direct edges. CIS
mapping inputs remain reviewed-only and cannot opt into a direct profile. Every
mapping workbook requires `format: xlsx` and a registered edition parser on its
owning version, with or without direct approval. Enforce this in registry
validation, not only when relate happens to read the workbook.

`approved` permits the existing direct reader for that exact registered path,
digest, size, owner edition and parser profile. It requires the owner's existing
review of that file's public mapping terms and `access: free` on its owner.
`reviewed` permits only the existing reviewed-key fallback, or no edges when
there are no reviewed keys. A licensed owner cannot mark a file `approved` in
this change. Extending direct admission to licensed owners needs a separate
source admission decision.

There is no inheritance from `Access`, a sibling file or an omitted value. There
is no runtime expiry clock: lapse is a reviewed registry edit from `approved` to
`reviewed`, followed by a new release. A changed source digest requires a fresh
review of direct approval even if the filename is unchanged. The registry diff
displays both together. The registry holds no source text or new text-derived
metadata.

`Access`, `licence_kind` and `licence_url` continue to classify version text.
The per-file field approves identity-level edges only. It neither grants body
access nor makes mapping comments public. Existing evidence dependency checks
still decide whether evidence can accompany an admitted edge.

## One admission decision

Add `registry.DirectMappingSources`, returning the known source names, unique
owner edition, exact registered file and explicit disposition. It is the shared
profile enumerator used by validation and `relate`; move the existing profile
switch from `registeredDirectSources` into it. The CSF catalog owns both
`nist-csf-withdrawals` and `nist-csf-references`. Its one approval changes both.
Resolve each direct catalog without requiring a supplied `parse.Table`: use the
closed direct-profile rules, require the selected file's exact role and format,
and validate selection even for a legacy parser with empty `parse_source`.
`Table(nil).Requirements` already uses `Default()`; the current gap is that
`validateWithTable` skips `SelectedSourceWithTable` for that legacy case.

Reject more than one file claiming `(owner edition, source name)`. Keep existing
`nist-olir` as the NIST 800-53 r5 to ISO 27001:2022 profile; each future
target-specific OLIR profile needs its own registered source name and explicit
owner/target rule. Do not rename existing public keys or add an arbitrary
source-name field. Reject malformed or unregistered profiles before any source
read, even if their disposition is reviewed.

Replace `sourceApproved(version)` in `internal/frameworks/relate/admission.go`
and `source_reader.go` with this resolution. For an approved source,
`readDirectSources` verifies digest and size, then reads only the registered
direct fields. A read, digest, parser or shape failure stops the build; it never
falls back to reviewed keys. Reject any reviewed-key row for that approved
owner/source, even if it duplicates a direct key. For every direct-capable
reviewed source name, derive its owner tuple from
`(row.from.code, row.from.version, row.source)` and require that exact tuple in
`DirectMappingSources` with disposition `reviewed`. An absent tuple, approved
tuple, wrong owner or wrong target profile is refused. Keep `reviewedOwner`'s
existing endpoint/profile checks and the separate CIS rule. For a reviewed
source, do not invoke its direct reader.

`Admit` continues to compute the whole expected key set and each key's `direct`,
`reviewed_key` or `reviewed_law` basis. The frozen registry controls that choice
at writing, artifact reuse, load and restored evaluation. A saved edge with a
now-wrong admission basis fails validation even when its public key is
unchanged. An unrelated file's approval cannot affect another owner/source. The
build may still snapshot and parse a reviewed catalog for control text and
public control identities under the version's access rules; that does not
approve its mapping fields.

## Versions and loss

Keep the current registry bytes in the snapshot manifest. Add a closed
`mapping_approval: file/1` parameter and the next relate recipe, version 7 with
`edges/3`, in `internal/frameworks/build/step_recipe.go`. Update
`build/relate_validate.go`, `build/relate_decode.go` and
`internal/frameworks/serve/open.go` together. Check the signing step reader in
`deploy/github/frameworks_release.py` against the same recipe fixtures. No edge,
corpus DDL or served response shape changes. Old recipe 4/5/6 runs use their
frozen registry and historical version-level rule only in their compatibility
decoder. A version 2 registry with an old relate recipe, or a legacy registry
with recipe 7, fails closed; never fill missing approval from `Access` in the
new path.

Update `internal/frameworks/registry/registry.go` parsing, capture parsing and
validation together. Snapshot creation and resume readers in
`internal/frameworks/build/snapshot.go`, `snapshot_read.go`, and the relate
artifact loaders pass their sealed recipe authority explicitly. Ordinary
registry validation requires version 2 for a new run only after cutover.
Preserve historical hashes and bytes rather than rewriting old snapshots.

Lapsing approval may remove edges and reduce public counts. Review that
identity-level loss in the downstream change list. Retain previously approved
keys only through the owner's reviewed-key file, with no automatic copy from
unapproved mapping text. Historical signed releases remain immutable. If a terms
change requires immediate withdrawal, stop framework serving until the
replacement release is active; this offline field is not a live revocation
mechanism.

## Proof and rollout

Use invented files only. A free version with an approved catalog and reviewed
workbook must preserve catalog edges while refusing direct workbook edges.
Exercise the inverse; a CSF approval change switches both named sources. Cover
missing, null, mistyped and unknown approval values, duplicates, unselected
catalogs, licensed approval, an unknown parser and a digest change. Test default
nil-table validation, a PDF mapping workbook, an owner without a parser,
duplicate OLIR profiles and reviewed rows with an absent or approved
owner/source tuple. Assert a reviewed direct reader is never called and an
approved reader failure never uses the fallback.

Hold reviewed keys fixed while mutating reviewed source bodies and comments.
Require identical public keys, counts, gaps and reduced downstream bytes. Prove
writing, resume, load and restored evaluation reject stale admission markers.
Test the version/recipe matrix with existing recipe 4/5/6 fixtures and recipe 7;
check that registry changes alter the snapshot and relate input hashes.

1. M backend slice, registry/admission readers: own
   `internal/frameworks/registry/`, `internal/frameworks/relate/` and synthetic
   tests. Add strict version 2 and explicit version 1 paths. Keep the checked-in
   version 1 registry and relate recipe 6 as the new-run default.
2. M backend slice, recipe readers: own `internal/frameworks/build/`,
   `internal/frameworks/steprecipe/`, `internal/frameworks/serve/` and tests.
   Admit recipe 7 without selecting it by default. `serve/open.go` currently
   admits relate versions 4, 5 and 6 only, so the compatible server must precede
   any recipe 7 corpus release.
3. S devops slice, release compatibility: own
   `deploy/github/frameworks_release.py`, relevant verifier fixtures and the
   release runbook. Ship the compatible image and confirm the host's stored
   [release floor](release-floor.md) is at that image before cutover; an older
   serving image must no longer be a rollback target. Keep old signed release
   verification. This design review did not inspect production floor state.
4. S backend/data slice, default cutover: upgrade `sources/frameworks.yaml`,
   switch new-run validation and relate recipe defaults together, and update
   `docs/design/frameworks-relate-recipes.md`, `frameworks-links.md` and
   `docs/runbooks/frameworks-release.md` in that same slice. Record approved
   dispositions from existing evidence; otherwise write `reviewed` explicitly.
   Start a new run only after the floor prerequisite, then evaluate and sign.

Run the touched registry/relate/build tests, Darwin and Linux frameworks tests,
recipe verifier tests and `make pre-push` before the implementation is pushed.
Rollback the software only with its matching registry reader and recipes. Serve
a previous signed release only if its direct-source approvals are still valid;
otherwise keep frameworks disabled or roll forward with reviewed/omitted edges.
The owner alone supplies new legal approval evidence; this proposal grants none.
