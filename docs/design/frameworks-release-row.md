# Control frameworks: reading release recipes

This note owns how code reads the step and index recipes a frameworks release
records, and how a resumed build trusts its stored artifacts. The recipes
themselves are owned by [build](frameworks-build.md),
[results](frameworks-results.md) and [ranking](frameworks-ranking.md).

## One validator per recipe

Each step recipe (snapshot, parse, relate, chunk, embed) and each index recipe
(dense, lexical, retrieval) has one closed validator per supported version in
[`steprecipe`](../../internal/frameworks/steprecipe/): `DecodeSteps` and
`DecodeIndex`. A validator takes the stored JSON and returns the typed recipe or
an error. It refuses missing, extra, null and swapped fields, unknown versions
and any value outside the version's contract. Readers keep no parameter checks
of their own.

Validators decode into typed values, then re-encode them and require the result
to equal the stored JSON as exact decimals (`MatchesJSON`). A stored value that
does not survive that round trip as written, such as `0.25000000000000001` for a
threshold, is refused. Bindings between artifacts compare stored JSON with
`EqualJSON`, which compares numbers as exact decimals of the canonical JSON,
never through a float, so `1` equals `1.0` and `-0` equals `0`. Every recipe
number token on both sides must be admissible, even when the two sides are
identical: it has at most 400 digits before any exponent, its exponent, if any,
is at most 400 in magnitude, and it parses as an exact rational; anything else
makes the comparison fail. The Python release readers apply the same rules, and
the shared recipe vectors carry the Go verdict for each edge case.

Value equality decides whether two artifacts agree; it never relaxes what is
signed. After a restore, released updaters compare a projection of the database
(release identity, schema version, row counts and recipes) with the manifest as
canonical bytes. Signing therefore requires the manifest to carry exactly that
projection, as canonical JSON bytes, as the verify job read it from the dump
being signed; `release.json` must carry the same recipe bytes. That projection
is fixed for a release, so every manifest signed for it carries the same bytes
and restores under every updater still in the rollback window; no signing
history is needed. PostgreSQL rewrites some number spellings when it restores
`jsonb` (for example `1e0` becomes `1` and `-0.0` becomes `0.0`), so signing
also refuses a dump whose release row has a recipe number that is not in plain
spelling: an optional minus sign, digits without leading zeros, an optional
fraction, no exponent, and never a negative zero. That spelling survives a
restore unchanged, and `pg_dump` never writes anything else.

The Python release readers enforce every value Go pins as a contract constant:
recipe versions, the chunk limit and prefix format, the embed, dense, lexical,
retrieval and draft constants, and the bootstrap source. Fields whose valid
values come from the Go parser registry, such as parser bindings and revisions
in the parse recipe, are checked in Python for shape only and are bound by the
recipe hash; Go is their only value validator, so a released updater never
refuses a later release because a parser was added. The shared vectors mark
those mutations as Go-only.

The law embed stage recipe hash has one implementation in
[`embedding`](../../internal/embedding/stage_recipe.go), used by the law writer
and the frameworks embed validator.

## One release row reader

Only [`releaserow.Read`](../../internal/frameworks/releaserow/read.go) reads a
frameworks release row. It returns the row after both validators succeed, and
`nil` with an error otherwise, so ignoring the error cannot yield recipe data.
Build, downstream projection, serving, evaluation, release checks and the
`corpus frameworks release-row` export all read through it.

A source test parses every non-test Go file in the module with the standard
library and inspects every string literal, including each operand of
concatenations and formatted queries, with SQL comments and quoted literals
removed. A literal outside `releaserow` that names the frameworks release table
or its recipe columns fails. Exceptions name an exact path and statement with a
reason; today they are four law statements that are identical in text to
frameworks SQL. A schema-qualified reference to the table is always a hit. Most
law statements are unqualified and told apart by law-only columns; that
heuristic, SQL that spells the table name from fragments, and alias tricks on
unqualified names are outside what the test can prove, and review covers them.
The test fails closed: a literal it cannot classify, such as a column named like
the qualified table, is a hit. One table test runs every invalid recipe fixture
through every reader entry point.

## Trusting stored artifacts on resume

Resume binds a report before any version, placeholder or measured rule: release
identity, build and dump digests, recipe hashes and the SHA-256 of `report.json`
recorded in the `evaluate` step manifest. It then recomputes every gate it can
derive from frozen inputs and stored case outcomes: gap totals, restored edges,
downstream files, metrics, filters, floors, the previous comparison and the
invariant verdict from its caller and class roster, then `quality_pass`. Raw
observations that cannot be recomputed, such as invariant mutation results, are
trusted only through the report hash.

The calibration record is verified the same way for every retrieval version: the
threshold, candidates, lookup count, both component rates and balanced accuracy
are refitted from the record's observations, and case IDs, order, labels and
counts are checked against the frozen cases.
