# Embedding registry rules

How every reader loads the
[registry and its reports](embedding-recipe-files.md#registry) and answers
questions about pairs. The Go loader is `internal/embedding/registry*.go`. The
Python reader must return the same verdict and the same reason code for the same
bytes. The shared cases in `internal/embedding/testdata/registry-cases.json`
hold both to it.

## Files

- The recipes directory holds `compatibility.json` and the reports that a listed
  pair uses, and nothing else. Refuse any other file, a directory and a symbolic
  link, hidden files included.
- A file name matches `^[A-Za-z0-9][A-Za-z0-9._-]*\.json$` in full. The Go
  loader applies the same rule when it starts, so a stray local file such as
  `.DS_Store` stops local builds and tests until it is deleted; the error names
  the file.
- A report that no listed pair uses is refused. To keep a
  [revoked report](embedding-runtime-upgrades.md#loss-of-equivalence), remove
  its pair from the class and keep the pair in `pairs`.
- A file has at most 1 MiB (1,048,576 bytes).
- JSON nests at most 65 containers, counting the root, as
  [`internal/exactjson`](../../internal/exactjson/canonical.go) enforces for
  other signed files. A value inside the 65th container counts as one level
  more, so that container must be empty. Reject unpaired surrogates and a byte
  order mark.

## Values

- An integer is a plain JSON integer. Refuse a fraction or an exponent even when
  the value is whole, such as `1.0` or `1e0`. `version` is exactly 1.
  `revision`, `dimensions` and `token_cap` run from 1 to 9223372036854775807.
- Report text is printable ASCII, so Go and Python hash the same bytes without
  escapes. `model` and the three revisions are one word without spaces.
  `language`, `tokenizer_library` and `runtime_library` are two such words
  separated by one space.
- The other report fields hold the constants of the
  [report](embedder.md#recipe-report). `runtime`, `backend` and `precision` must
  together name one side.
- Pair IDs that differ only in letter case count as repeated, because their
  proof directories collide on a case-insensitive file system. A reference to a
  pair must still match its case. Never change or reuse an ID once it is merged;
  review enforces this, since a loader sees one revision.
- The two reports of a pair agree on model, resolved revision, tokenizer hash,
  pooling, normalization and dimensions.

Match every pattern against the whole value. In Python use `fullmatch`, because
[`$` also matches before a final newline](https://docs.python.org/3.14/library/re.html#regular-expression-syntax).

## Classes and selections

- The patch-only rule applies between a class member and its reference. A listed
  pair outside a class may differ from the others in any field that a report
  lets vary.
- `language` has the form `<name> <major>.<minor>.<patch>` with plain decimal
  numbers when two pairs differ in it. A prerelease, a missing patch or a
  leading zero refuses the class.
- The loader requires exactly the proofs of the changed sides and platforms, in
  any order, and a well-formed digest in each. It never opens a proof. The
  [CI validator](embedding-recipe-files.md#verification-and-distribution) does.
- `service_pair` and `writer_pair` are selected independently and may be
  incompatible with each other. Neither the loader nor the CI validator forbids
  that.

## Check order and reason codes

Stop at the first failure. The order decides the code when several rules fail.

1. **File list**, in name order, each entry `file_name` then `file_type`. Then
   `missing_registry`.
2. **Registry**: `file_size`, `json`, then the shape in declared field order
   (`null`, `type`, `fields`, `integer`), then `version`, `revision` and
   `no_pairs`.
3. **Reports**, in name order, each completely before the next: `file_size`,
   `json`, the shape as above, `report_text`, `digest` and `report_component` in
   field order, `report_number`, `report_fixed`, `report_runtime`, and
   `ambiguous_report` for a digest that an earlier report has.
4. **Pairs**, in listed order: `pair_id`, `repeated_pair_id`, then for the
   document and then the query `digest`, `no_report` and `report_side`, then
   `shared_fields` and `repeated_digest_pair`. After the last pair,
   `unused_report`.
5. **Selections**: `service_pair`, then `writer_pair`, each `unknown_pair`.
6. **Classes**, in listed order: the reference (`unknown_pair`,
   `class_overlap`), the fixture `digest`, `no_members`, then each member
   (`unknown_pair`, `class_overlap`, `language_patch`), its proofs in listed
   order (`proof_surplus`, `digest`) and `proof_missing`.

`json` covers syntax, encoding, duplicate keys, trailing data and nesting.
`fields` covers a missing, unknown or differently spelled field. `integer`
covers every value of an integer field that is not a plain integer in the signed
64-bit range; a plain integer below 1 gets the field's own code. `proof_surplus`
also covers a repeated proof and an unknown side or platform.

The codes are exact and shared through
`internal/embedding/testdata/registry-cases.json`. Go and Python run every case
in it. A new rule or code adds its case in the same commit. The Python reader of
the [updater payload](embedding-recipe-files.md#verification-and-distribution)
sees names and bytes only, so `file_type` cannot occur there and the cases with
a directory or a symbolic link do not apply to it. An error message is short
printable ASCII and cuts echoed values.

## Decisions

An unlisted pair is in no class and is served by no image. Two pairs compare by
both digests together, so a crossed pair of two listed sides is unlisted.

Each language has one decision function behind two entry points:

| Entry point in Go    | Question                                                                                                | Used by                                                                               |
| -------------------- | ------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `ServiceAccepts`     | May the image serve this stored pair? The pair is listed and equals `service_pair` or shares its class. | Every serving, preflight and rollback check                                           |
| `InOneApprovedClass` | Are both pairs listed members of one class? Nothing else.                                               | The [MRR comparison](evaluation-mrr-tolerance.md#when-the-tolerance-applies), only it |

The MRR comparison tests exact equality of the two dense recipes first and adds
`InOneApprovedClass`. Equal recipes outside the registry, such as test recipes,
therefore still compare equal, and a listed pair in no class is in one class
with nothing, itself included.

A serving check never uses the second: two pairs of one class can both be
incompatible with the image. `Lookup` answers only whether a pair is listed, for
[offline verification and restore](embedding-recipe-files.md#bridge-registry).
