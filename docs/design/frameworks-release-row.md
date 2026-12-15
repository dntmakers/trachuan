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
never through a float.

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
