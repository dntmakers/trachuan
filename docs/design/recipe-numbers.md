# Recipe numbers

This note owns how every reader of a law or frameworks recipe reads and compares
the numbers in it. One Go package, [`exactjson`](../../internal/exactjson/),
implements the rules; each Python release tree has one number module that
follows them.

## Reading a recipe

A validator decodes the stored JSON into typed values, then re-encodes them and
requires the result to equal the stored JSON as exact decimals (`MatchesJSON`).
A stored value that does not survive that round trip as written, such as
`0.25000000000000001` for a threshold or `1.20000000000000001` for `k1`, is
refused. Integer fields accept only what Go's `encoding/json` accepts for the Go
integer type, so `1024.0` and `1e3` are refused.

A law build record may omit a recipe or carry it as `null`; a recipe that is
present is validated. The release row and the signed manifest require every
recipe. A current evaluation report has lowercase ASCII top-level keys and
carries all five recipe digests; from report version 2 it also carries the
retrieval recipe, and a version 1 report carries none. The release export and
the signer add the signing policy: the scorer, abstention status and recipe
version each report version allows. Go and Python hold the same tables, and
paired tests run both. In a report or a calibration artifact, only the numbers a
reader uses are matched exactly; every other number must still be a finite
float64, in Go and in Python.

## Comparing two artifacts

Bindings between artifacts compare stored JSON with `EqualJSON`, which compares
numbers as exact decimals of the canonical JSON, never through a float, so `1`
equals `1.0` and `-0` equals `0`. Every recipe number token on both sides must
be admissible, even when the two sides are identical: it has at most 400 digits
before any exponent, its exponent, if any, is at most 400 in magnitude, and it
parses as an exact rational; anything else makes the comparison fail. The check
walks both sides whole, including keys and array items only one side has, and a
value of an unknown type is an error, not a difference. A recipe is also a JSON
object that nests at most 64 levels below its top-level value, whose keys are
printable ASCII, and in which no object repeats a key in the same or another
letter case; the readers refuse anything else at entry, for typed and opaque
recipes alike. Other JSON fields keep the general parsers' 4,300-digit integer
bound.

Each record that carries a recipe has one reader, and every caller goes through
it: the law build record, release row, evaluation report, calibration, signed
manifest and predecessor capsule, and the frameworks build steps. Once a run has
verified an artifact's manifest, every later read in that run of one of these
records, or of evidence findings, either reuses the verified bytes or is bounded
in size and checked against the digest held from that verification before
anything decoded from it is used. A manifest opened again counts as such a
member: its bytes are checked against the artifact hash held in memory before a
digest is taken from it. Runs that did not opt in to the bounded artifact reader
keep the size limits they had: their manifest and previous-report reads are
checked against the held or pinned hash but have no size bound, and their
predecessor findings read stops one byte past the length the verification
counted. The identity and changes sidecars are outside this rule. Guard tests
hold the reader and the handoff: an artifact's file name and the recipe columns
in a `SELECT` may appear in non-test Go only in the reader, the writer and
exceptions listed by path, function and reason. The guards scan
`apps/corpus/internal` and `internal/frameworks/build` and read literals; a file
name or SQL assembled at run time, an alias, a reference outside those trees and
a new read inside a listed exception are accepted limits. A signing command
reads each artifact once, runs every check and builds everything it signs from
those bytes, and publication runs the same checks with the same dispatch pins
that authorized preparation.

Value equality decides whether two artifacts agree; it never relaxes what is
signed. Each release path states what its signer compares as bytes.

Go matches JSON keys without regard to letter case, and the last match wins. The
frameworks signer therefore refuses a `report.json` or `build.json` in which two
keys of one object differ only by letter case. It also checks the shape of
`case_counts` in both files as the Go report reader does, and is stricter than
the Go build reader, which accepts an alias or an omitted zero count there.

## Spelling at first signing

Released updaters compare recipes as bytes, both with the restored release row
and with what the running server reports. The server writes numbers with Go's
JSON encoder, and the signer writes the manifest with Python's canonical JSON. A
first signing therefore accepts a recipe number only when both writers spell it
the same way, as given: a whole number as digits without leading zeros, with a
minus sign if negative; any other number as the shortest decimal that reads back
as the same float64, without an exponent or trailing fraction zeros. Negative
zero is refused, and so is a value either writer spells with an exponent: a
nonzero number below 1e-4 in magnitude, or a number of 1e21 and above in a float
field. A whole number in an integer field or an opaque recipe stays digits at
any admissible size. PostgreSQL keeps this spelling when it restores `jsonb`,
and `pg_dump` writes nothing else for such a value. The rule covers all four law
recipes and every frameworks recipe, typed or opaque.

## Shared vectors

Go generates the edge cases with its own verdict into
[`frameworks-recipe-vectors.json`](../../deploy/github/testdata/frameworks-recipe-vectors.json)
and
[`law-recipe-vectors.json`](../../deploy/github/testdata/law-recipe-vectors.json);
Go and both Python trees run every case and must agree. The first-signing
spelling cases are in
[`law-signing-spelling-vectors.json`](../../deploy/github/testdata/law-signing-spelling-vectors.json).
A law lexical or retrieval case carries two verdicts: `shape_valid` is what the
Go decoder accepts and `valid` adds the values the current code supports. The
signing readers follow `valid`. The host readers follow `shape_valid` and take
the supported values from the running server's probe, so a released updater
never refuses a recipe a newer server supports.
