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

## Comparing two artifacts

Bindings between artifacts compare stored JSON with `EqualJSON`, which compares
numbers as exact decimals of the canonical JSON, never through a float, so `1`
equals `1.0` and `-0` equals `0`. Every recipe number token on both sides must
be admissible, even when the two sides are identical: it has at most 400 digits
before any exponent, its exponent, if any, is at most 400 in magnitude, and it
parses as an exact rational; anything else makes the comparison fail. The check
walks both sides whole, including keys and array items only one side has, and a
value of an unknown type is an error, not a difference. Other JSON fields keep
the general parsers' 4,300-digit integer bound.

Value equality decides whether two artifacts agree; it never relaxes what is
signed. Each release path states what its signer compares as bytes.

## Shared vectors

Go generates the edge cases with its own verdict into
[`frameworks-recipe-vectors.json`](../../deploy/github/testdata/frameworks-recipe-vectors.json)
and
[`law-recipe-vectors.json`](../../deploy/github/testdata/law-recipe-vectors.json);
Go and both Python trees run every case and must agree. A law lexical or
retrieval case carries two verdicts: `shape_valid` is what the Go decoder
accepts and `valid` adds the values the current code supports. The signing
readers follow `valid`. The host readers follow `shape_valid` and take the
supported values from the running server's probe, so a released updater never
refuses a recipe a newer server supports.
