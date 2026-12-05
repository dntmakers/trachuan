# Classification taxonomy identity

Proposed prerequisite for [trial reuse](classification-trial-reuse.md) and
[filtered selection](classification-trial-selection.md). A manual override
changes eligibility and build provenance, but does not by itself change a
model's taxonomy. Separate the tree identity from the full taxonomy input
identity before enabling reuse across releases.

## Identities and storage

Keep `taxonomy_version` in release rows, assignment rows and historical
snapshots as the existing full input hash. Its bytes remain SHA-256 over the
length-prefixed mapping, custom and overrides bytes in that order, with each
length an unsigned 64-bit big-endian integer. Existing releases keep their
identities and need no DDL migration.

Add
`taxonomy_tree_sha256 = SHA256(len(mapping) || mapping || len(custom) || custom)`
using the same length encoding, and
`taxonomy_overrides_sha256 = SHA256(overrides)` over the exact override bytes.
Use `ReadTaxonomy`'s existing missing-custom/overrides default `[]\n`. Without a
mapping, all taxonomy identities are absent; never hash missing input into a
usable tree. The full input hash still binds overrides and enters the build
input hash. Serving precedence and the taxonomy version stored on assignments
stay unchanged.

Freeze both new hashes in the run snapshot and `build.json`, with the full
`taxonomy_version`. Retain the mapping/custom/overrides bytes in the verified
build input artifact so all three hashes can be recomputed. The build record
must bind the same release build input/recipe hashes read from the source
transaction. CLI selection and pack read this metadata through the artifact
store; they cannot substitute the current checkout's taxonomy for a release's.
Add `TreeVersion` and `OverridesHash` in
`apps/corpus/internal/taxonomy/version.go` and `stage/build/taxonomy_input.go`.

## Classification binding

New classification recipe version 2 uses the tree hash in its existing
`taxonomy_hash` field. New family/article artifact versions and classification
set version 2 state `taxonomy_tree_sha256` explicitly. Bind coverage, replay,
recipe validation, policy comparison and set reads to that tree hash. Keep the
full source taxonomy hash and override hash only as build provenance, not as
classification compatibility requirements. Eligibility is always recomputed
against the target build, so a new manual exclusion still suppresses an old LLM
outcome for its article.

The policy also retains the exact ordered document menu. `loadFamilies`
currently uses provision counts and child existence to choose that menu; equal
tree hashes alone do not prove equal menus. If a changed override changes menu
membership, its request bytes and policy may legitimately differ. Do not discard
menu, model, effort, prompt or schema differences to force reuse.

Update `classify/recipe.go`, `article_artifact.go`, `openai_pack_source.go`,
`openai_pack_verify.go`, `openai_pack_output.go`, `classification_set.go`,
`classification_gate_inputs.go`, trial state/plan builders, CLI input loaders
and the build/eval classification readers. `ReadClassificationSet` receives the
target tree identity, not the full release taxonomy hash. Preserve existing
version-specific readers and the strict qualification check separately from
archive verification.

## Legacy evidence bridge

A full legacy hash cannot be decomposed into a tree hash. Extend the reuse
catalog with a closed legacy-taxonomy binding: the full hash and retained exact
`mapping.yaml`, `custom.yaml` and `overrides.yaml` byte references. Verify all
three against the legacy hash before deriving the tree hash. Historical Git
blobs are acceptable byte sources; filenames, a current menu, release names or
an operator's asserted hash are not proofs. Copy verified bytes under the reuse
root and bind their digests in its immutable index. The current target's bytes
can prove a legacy binding only when its full hash actually matches.

A verified version-1 set can use that binding without its original build or paid
archives. The set's canonical bytes and digest prove its recorded triples,
outcomes, document links and old policy; the taxonomy byte proof supplies only
the tree identity. Missing legacy bytes leave compatibility unavailable. Do not
reinterpret the old `taxonomy_version` as a tree hash or rewrite any old recipe,
set, state, request or result bytes.

A v1 set retains document request hashes but no article request hashes or raw
bodies. Import those document hashes as locked keys. For an article not excluded
by compatible triple coverage, same-model history for its document/anchor with
no retained request proof is opaque: give the planned group a non-submitting
`reuse_incompatible` disposition rather than assume changed text or grouping
proves different paid bytes. A different model is distinguishable in the body;
otherwise restore request evidence to establish a new key. This conservative
rule preserves the no-repeat guarantee when compact sets outlive paid archives.

After original recipe and policy hashes validate, one explicit compatibility
projection normalizes the supported recipe-1 identity fields in memory: set
recipe version to 2, replace `taxonomy_hash` with the proven tree hash, and
replace the article's verified `source_recipe_hash` with the normalized document
recipe hash. Remove only `families_sha256` when constructing the policy as
before. First verify the original article source hash matches its original
document recipe. Every other field and the menu remain exact. Compare this
normalized policy to the target recipe-2 policy; keep the original hashes in
provenance. Unknown recipe versions or changed semantic fields cannot use this
bridge. Recipe-2 archives use their tree identity directly.

An exact request-key match with incompatible or unprovable semantic reuse is a
non-submitting `reuse_incompatible` gap disposition for its selected anchors. A
document-level disposition propagates to its selected articles. Preserve the key
claim and source evidence reference; do not abort unrelated requests and do not
make another paid call. This disposition is unresolved coverage, so the next
selection revisits it without spending until compatible proof exists. It never
masquerades as a provider failure or a successful assignment. The union set can
retain the explicit gap with its blocked-request provenance.

## Delivery and proof

M backend slice before request reuse: own `apps/corpus/internal/taxonomy/`,
`apps/corpus/internal/stage/`, `apps/corpus/internal/run/`,
`apps/corpus/internal/classify/` and matching CLI loaders/tests. Ship readers,
legacy byte bindings and compatibility projection before switching new recipes
and set production. Existing running trials retain their recipe and collect
under their original state version. A rollback collects them with a compatible
reader; it cannot rewrite their taxonomy identity or unlock their paid keys.

Update these documents in the implementation slice, keeping each fact in its
owner: `docs/design/taxonomy.md` for the two hashes; `classification-results.md`
for identity/replay; `classification-openai.md` for new artifact and round
formats; `classification-publish.md` for set matching and legacy conversion;
`pipeline.md` for frozen run fields; `index.md` for build metadata; `data.md`
and `corpus-schema.md` to distinguish the unchanged release/assignment version
from tree identity. Keep this note, `classification-trial-reuse.md` and
`classification-trial-selection.md` aligned. No ADR decision, seed rule, manual
precedence or quality floor changes.

Tests hold tree/menu/request bytes fixed while changing only overrides: the full
build identity and eligibility change, recorded eligible triples remain
reusable, normalized policy and reference scoring stay equal, and Create sees no
recorded key. Then change a mapping name/parent/status, custom node, menu or
model and require the appropriate compatibility miss. Prove a forged legacy
binding fails, a genuine v1 set survives without paid archives, and an
incompatible exact key becomes a non-submitting gap while unrelated work runs.
Validate canonical bytes using each version's wire type before normalization.
Run touched taxonomy, classification, CLI and build/eval tests plus the checks
in the selection note; use no paid calls.
