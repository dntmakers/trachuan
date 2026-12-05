# Serialized retrieval recipe and checks

This note owns the serialized form of the retrieval recipe and its checks; it
was split from [retrieval recipe](retrieval-recipe.md).

`retrieval_recipe` contains versions 2 to 5 (version 1 had cap 3 and no tail),
`dense_depth`, `lexical_depth`,
`ann:{pool_min,pool_multiplier,ef_max,iterative_scan,plan_cache_mode, max_scan_tuples,scan_mem_multiplier,fallback}`,
`rrf:{k,dense_weight, lexical_weight,routed_lexical_weight}`, `ties:"score-id"`,
`routing:"vn-number/1"`, `group:"nearest-khoan"`, `reducer:"max"`,
`hydrate_multiplier`, `document_cap`, `non_current_tail`,
`backfill:"demoted-order"`, `family_collapse`,
`context_scope:"number-routed/1"`, `validity:"document-dates/3"`,
`default_in_force_only:true`, `query_gate:"vn-marks/1"`,
`evidence:"source-spans/1"`, `evidence_rune_cap`, `relation_cap`,
`relation_evidence_rune_cap`,
`abstention:{statistic:"first-group-best-member-cosine",threshold, status:"provisional-old-product"|"old-product+development",calibration_sha256}`.
Version 3 adds the fixed field `sibling_merge:"article-clauses/1"` after
`family_collapse`. Version 4 retains that field and replaces `query_gate` in
place with `"vn-restore/1"`, defined in
[search without diacritics](unaccented-queries.md). Hash compact fixed-field
JSON. Serving accepts the exact supported policies with each release's own
calibration.

Deploy a server that accepts versions 2, 3 and 4 and update the
[release floor](release-floor.md) before activating the first version 4 release.
Builders and calibration then write recipe 4 for new corpus runs. Recipe 4 needs
no corpus schema, chunk, lexical or embedding change. Retained releases with
recipes 2 and 3 keep their original query gate, including after a rollback. A
server that accepts only recipes 2 and 3 refuses recipe 4. A signed release
keeps its recipe and dump bytes. Keep version 2 support while any retained
release uses it.

## Recipe 5 and compatible readers

Proposed recipe 5 keeps recipe 4's fields and values, except `version:5` and
`routing:"vn-number/2"`, which pins `document-number/3` under
[normalization](normalization.md). Recipes 2 to 4 retain `vn-number/1` and
`document-number/2`; a bridge must dispatch their number matching explicitly. Do
not reinterpret stored `number_norm` under a newer global function.

[Evaluation](evaluation.md#cache-and-report-format) pairs report 5 and
`agent-eval/6` with retrieval 4 or 5. Both recipes require `vn-restore/1`;
recipe 5 additionally requires its exact `vn-number/2` policy. Reports 2 to 4
still allow only their existing retrieval 2/3 pairings and scorers. Report 5
with retrieval 2/3, retrieval 5 in an older report, unknown versions and wrong
scorers remain invalid. Membership, rejection checks and fixture comparisons
retain their current rules; adding recipe 5 cannot bypass them.

Bridge updates must cover Go `evaluation/previous_pairing.go`, report emission
and current-report validation, plus Python `deploy/github/corpus_comparison.py`
and its callers. Test valid 5/6/4 and 5/6/5 triples (report/scorer/recipe),
invalid cross-pairings, recipe-4 previous to recipe-5 current comparisons, a
recipe-5 previous report, unchanged old-product membership and rejected changed
membership. No scorer or report version bump is needed. Recipe changes still use
strict non-regression, without the corpus-only MRR tolerance.

Both documented abstention statuses are supported values for each otherwise
exact supported retrieval policy. Validate the status enum before comparison;
remove only threshold and calibration hash for policy matching. A builder picks
the status before draft-policy hashing as [calibration](calibration.md) defines.
Unknown statuses, extra fields and arbitrary combinations still fail closed. A
status change changes the hash within a version; it is not grounds to ignore
that field in signed compatibility checks.

The bridge accepts old and new chunk, lexical and retrieval policies. The
[capability probe](recipe-compatibility-probe.md) advertises supported sets only
under an explicit response contract; old invocations keep their old shape. The
bridge keeps old corpus writers until the ordinary floor-setting release is
committed and confirmed. Only the later enabling release writes chunk 3, lexical
2 and retrieval 5 in a new corpus, then activates the signed image/corpus pair.
No corpus schema or dense recipe changes. The signed manifest, release row,
`build.json`, calibration and evaluation must agree on the selected policies.
Historical signed artifacts retain their exact bytes and validation contract.
[Delivery](next-recipe-delivery.md) owns the complete rollout and checks.

Any status or date eligibility change bumps `validity`, and any class
eligibility change bumps `context_scope`, even if the response shape is
unchanged. Version 2 records exclusive `eff_to` and the consolidated-status
eligibility rule above. Rebuild and re-evaluate under the new recipe; do not
reuse version 1 eligibility caches or relabel an old release.

Required checks include versioned validation and
[restoration](unaccented-queries.md#contract-tests), document-number boundaries,
ambiguous/unknown references, raw dense bytes, both validity modes, missing
dates, lexical-only top hit cosine, equal-score ties, roll-up and cap/backfill,
bounded evidence, expired separation, exact plan, ANN loss/fallback and pooled
connection settings restored after errors. First-party algorithm references:
[RRF](https://cormack.uwaterloo.ca/cormacksigir09-rrf.pdf) and
[pgvector indexing](https://github.com/pgvector/pgvector#indexing), cited in the
local study; no new external measurements or optimality claim.
