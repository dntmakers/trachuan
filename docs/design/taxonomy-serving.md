# Taxonomy serving

This note owns subject membership, counts and serving checks.
[Subject taxonomy](taxonomy.md) owns import and classification.

## Membership

The release's `taxonomy_node.parent_id` chain alone defines a subtree, including
its root. Codes are stable identifiers, not paths. `taxonomy_node.path` is a
build-validated projection of that chain and may implement the same test in SQL.
A code prefix never establishes membership or a level-2 family.

A node is served when it is `active` and its subtree holds at least one
effective assignment; any other code is unknown as a requested node in every
read path and filter. Every active node with a parent has an active parent.
`corpus taxonomy check` and build validation enforce that rule for package and
custom nodes; a release cannot keep an active child below a retired parent.

Assignments sit on the provision they name (seeds on articles). Resolve a
provision's effective nodes per family along its ancestry: the nearest
provision, itself first and then its ancestors, that holds entries in that
family decides. Apply the [data](data.md) method precedence at that provision;
an exclusion in the winning method removes the whole family. The input check and
build validation reject mixed include and exclude rows for one provision in one
family. A clause inherits its article's nodes unless the clause has an entry in
that family. A clause's manual inclusion or exclusion wins over a seed on its
article.

A provision belongs to node N exactly when at least one effective node is N or a
descendant of N. A document belongs when at least one of its provisions belongs.
Resolve effective assignments before this test; raw assignments and the document
entry's capped top-10 node list are insufficient. A family is the node's actual
level-2 ancestor, including itself at level 2.

This rule governs taxonomy trees and paths, `NodeDocument` lists and provision
counts, search `nodes[]` membership and the evaluation filter gate. Search
remains an [ordering preference](retrieval.md#filter-contract).

For `quality_gaps`, only the requested node must be served. Its node branch
matches every `taxonomy_node` in the requested subtree regardless of status or
provision count, using the full stored parent graph or its validated path. This
includes gaps on retired or empty children. Its document branch uses effective
document membership, even when the gap names another node. Either branch may
match; a gap with neither endpoint is outside. The served-node index must not
limit the gap node branch.

For example, after `1.1.c1` moves from `1.1` to `2.3`, its assignments belong to
`2.3` and its ancestors, and to `1.1.c1` itself. They no longer belong to `1.1`
unless another effective node places the provision there. The unchanged code
continues to resolve. This keeps a tool-guided search consistent with the tree
an agent just read.

Each node carries its sibling `ordinal`: active package siblings in package
order, then custom siblings in file order, then retired siblings in code order;
and the counts of distinct provisions with an effective node in its subtree and
of their documents. The build computes both. It places a retired node under its
recorded parent at the parent's level plus one and leaves out a retired node
that would fall below level 4. Every mapping and custom node reaches a chủ đề
through its parents in at most four steps; any other chain, including a cycle,
fails `corpus taxonomy check` and the build.

Each classification layer is gated by its own
[evaluation rows](taxonomy.md#evaluation-gate): a release serving `inherited`
assignments must pass the inheritance rows, and one serving `llm` assignments
the LLM rows. Seeds and overrides need no classification floors. Every release
that serves nodes must pass the [filter gate](evaluation.md#metrics).

## Implementation boundary

At `Open` and `OpenDraft`, load and validate the immutable release's parent
graph once, then derive an inclusive ancestor index for all served nodes. Each
list runs from the root through the level-2 family and any deeper ancestors to
the node itself; a root's list contains only itself. Store the index on the
engine and hand the same read-only map to collection as `Arms.NodeAncestors`.
Neither the engine nor a caller may mutate the map or its lists. Search and
`PagedHits` use it without another graph query. The index is internal and never
expands the public `nodes` object.

Retain the `SchemaVersion >= 5` guard. Schema 4 is still admitted by
[`SupportedSchemaVersions`](../../internal/corpusdb/schema.go) and
[`openEngine`](../../internal/retrieval/engine.go); it has no taxonomy. Open it
with an empty index and no taxonomy query. Versions 5 through 9 load the index.

A caller's unknown, retired or empty requested node is `invalid_request`.
Missing ancestry for an internally returned effective node is an engine error,
never an outside match, request error or prefix fallback. Validate requested
nodes before query acceptance as today. An unaccepted query with valid filters
still returns its empty abstention and original reason. `Collect` attaches the
engine metadata even on its early return; filtering an unaccepted query does not
require hit ancestry. There is no embedding or candidate query for it.

One shared effective-assignment resolver serves `effective_nodes.go`, the
taxonomy document list and the gap document branch. Build counts and their
validation use the same resolver, so method precedence and family-wide
exclusions cannot diverge. Apply subtree membership only after resolution.

Change these production files:

- `internal/retrieval/taxonomy_membership.go` (new): graph validation and the
  inclusive ancestor index.
- `internal/retrieval/engine.go` and `prepare.go`: load the index at open, store
  it on the engine and validate requested codes.
- `internal/retrieval/types.go`, `collect.go`, `filter.go`, `search_walk.go`,
  `search.go` and `paged_hits.go`: carry the read-only index, preserve empty
  abstentions and propagate missing internal ancestry as an engine error.
- `internal/retrieval/effective_nodes.go`, `taxonomy_sql.go` and `gaps.go`:
  share the resolver, remove code-prefix predicates and keep the gap node branch
  independent of served descendants.
- `apps/corpus/internal/taxonomy/files.go`: reject an active package node below
  a retired parent; custom parent validation already rejects it.
- `apps/corpus/internal/stage/build/taxonomy_seed.go` and
  `taxonomy_validate.go`: share count resolution, reject mixed include/exclude
  rows per provision/family and validate active parents.
- `apps/corpus/internal/evaluation/filter_gate.go`: derive family selection and
  outside families from ancestor lists and served levels.
- `internal/retrieval/search_cursor.go` and `paged_hits.go`: implement the
  [search cursor version](retrieval.md#filter-contract).

## Tests first and release

Before implementation, add moved-node fixtures to
`internal/retrieval/taxonomy_integration_test.go`, `filter_integration_test.go`,
`gaps_integration_test.go` and `paged_hits_integration_test.go`, and to
`apps/corpus/internal/evaluation/filter_gate_test.go`. Move a node across both
level-2 families and roots while keeping its code; update the fixture's path,
family ids and counts as a real build does. Keep both parents served using other
assignments. Assert self and new-ancestor membership, absence from old
ancestors, the displayed path, distinct counts and parity through search and
`PagedHits` in exact and ANN modes. The regression must fail with prefix code.

Cover nearer clause exclusions and replacement assignments, multiple families, a
node outside a document's top 10, and a provision with several matching nodes
that counts once. Test gaps on empty and retired descendants under a served
parent, node-only and document gaps, and disagreeing endpoints. Check first and
later pages, outside counts and reachability exactly once. In `filter_test.go`
and `search_cursor_test.go`, distinguish invalid requested codes from missing
internal ancestry and reject old cursors. A valid node plus an unaccepted query
must still abstain without embedding or candidate collection.

In `internal/retrieval/engine_open_integration_test.go`, prove root-to-self
ancestor order, one graph load across repeated searches and schema-4 opening
without taxonomy access. In `apps/corpus/internal/taxonomy/files_test.go` and
`apps/corpus/internal/stage/build/taxonomy_load_integration_test.go`, reject
active children of retired parents and tampered mixed include/exclude rows;
prove the shared resolver's counts against the serving paths.

The reader correction ships in an image: moved-node inside/outside flags,
filtered positions, outside counts, gap selection and taxonomy document lists
may change. Validate the active and retained releases against the parent and
assignment invariants before deployment. No corpus schema or retrieval recipe
version changes. Existing well-formed dumps need no rebuild; correcting stored
parents, assignments or counts requires a new evaluated
[corpus release](corpus-release.md), never an in-place repair. Rerun exact/ANN
product evaluation and the filter gate on the same dump with fresh
software-bound caches; retain the existing gates and unfiltered recall/MRR.
