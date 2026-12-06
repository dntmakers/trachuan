# Gap finding wire validation

Apply these checks to every schema 3 finding and every schema 2 predecessor
consumed by a schema 3 proof, including accepted and carried occurrences. The
[profile](gap-detector-profile.md) owns registry pins;
[profile verification](gap-profile-verification.md) owns recipes, subject and
discriminator mappings, and current severity rules. These read checks change no
registry or recipe preimage. Standalone historical readers and manifest-only
re-signing retain their original bytes and behavior.

## Closed objects and field types

Validate raw JSON before typed decoding: reject duplicate, unknown, case-varied
or missing keys, invalid UTF-8/unpaired surrogates, trailing data and null in
any nonnullable position. Use each schema's own closed field sets; schema 2
cannot acquire schema 3 fields. Preserve numeric tokens until their grammar and
range have passed. Never coerce strings, floats, booleans or absent fields.

Every finding has exactly `key`, `detector`, `subject`, `discriminator`,
`fingerprint`, `semantics`, `severity`, `first_rel`, `status`, `carried`.

| Field                | Required wire value                                                                                                                           |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `key`, `fingerprint` | String matching `^sha256:[0-9a-f]{64}$`                                                                                                       |
| `detector`           | Nonempty string naming an id in that file's compiled profile                                                                                  |
| `subject`            | Object with exactly `type` and `fields`; type equals that detector's subject; fields is an array of nonempty strings in its exact shape/order |
| `discriminator`      | String equal to that detector's mapped value; `""` is allowed only where the mapping requires it                                              |
| `semantics`          | JSON integer equal to the admitted semantics; historical findings require 1                                                                   |
| `severity`           | String in the detector/schema/carry-specific allowed set below                                                                                |
| `first_rel`          | String passing the release-name and occurrence checks below                                                                                   |
| `status`             | Exactly the string `"open"` or `"accepted"`                                                                                                   |
| `carried`            | JSON boolean `true` or `false`, required even for accepted findings                                                                           |

Reject malformed fields before checking status or matching a decision. Every key
must be unique and equal the hash of its validated detector, typed subject and
discriminator. Never normalize identity strings or change historical keys. All
strings must satisfy their existing public identity rules; empty strings, NUL
and whitespace are never substitutes for a required identity.

Count entries have exactly `complete`, `severity`, `observed`, `not_observable`,
`excluded`. `complete` is the JSON boolean `true`; severity equals specification
severity. Counts are JSON integers in `[0,9223372036854775807]`. Require exactly
the detector ids of that file's profile, including zero counts. Apply the same
range to release gate counters and reject int64 overflow in every derived sum
before comparing an invariant.

`new`, `gone` and `carried` are arrays of unique, sorted prefixed hash strings.
`carried` equals the set of findings whose boolean is true; it is disjoint from
`new` and `gone`. `gone` has no current finding. `new` contains exactly the
noncarried findings whose `first_rel` equals that file's release. Every other
current key inherits its occurrence or is carried under the profile rules.

Each unmatched decision has exactly `id`, `key`, `fingerprint`, `semantics`,
`first_rel`. Its id follows the existing knowledge-entry id grammar; key and
fingerprint use the hash rule above, semantics is a positive JSON int64, and
`first_rel` passes release-name validation. Unmatched decisions can name a
noncurrent semantics or occurrence, so their values authorize no inheritance.
Decision records and key lists receive the same type checks even when empty or
when every finding is accepted.

## Historical profiles and severity

Supported schema 2 registry bindings are `"sha256:"` plus:

- `53c5f4b2ba02ce3ffa7c98ec15b4efa4ba9878047f8af85d9ed41bdfdd639534`: the six
  cross-signal ids excluding the OCR-label and tree-divergence detectors.
- `26b1fc88be8a44fd4c63d51ce161794681e3fa8534530c95def3c56e5569e3f9`: all eight
  cross-signal ids.

Every schema 2 finding uses semantics 1. Its severity equals its historical
specification, except `unmatched_operative_claim` permits `"review"` and
`"info"` whether fired or carried. The historical writer retained a carried
finding's severity, so an accepted, carried `"info"` claim is valid input. No
historical cross-signal profile permits `"blocking"`. `severity` must be an
allowed string. `carried` must be a JSON boolean.

Schema 3 keeps the
[current fired-versus-carried rules](gap-profile-verification.md#findings): a
newly fired claim permits review/info, but a carried claim refreshes to review
while preserving fingerprint, semantics and `first_rel`. Apply that refresh
before recomputing decisions; status does not bypass validation. All other
findings use their specification severity. Migrated `knowledge_stale` uses
semantics 2 and cannot be carried.

Verify the signed predecessor hash and bindings before using these records.
Validate every record before accounting, inheritance or decisions. Unknown
historical profiles or malformed occurrences refuse the entire schema 3 proof.
Historical fingerprints remain authenticated producer assertions because their
raw inputs are absent. Signed historical absence alone means an empty set.

## Release names and occurrence order

All finding `first_rel` values, release bindings and decision `first_rel` values
use the signed law manifest's release-name rules from
[`releaseverify.release`](../../internal/releaseverify/manifest.go): full match
`[0-9]{8}(?:_[1-9][0-9]*)?`, year 0001 through 9999 and a valid Gregorian
calendar date. Reject invalid leap days, year 0000, `_0`, `_01`, signs,
whitespace and non-ASCII digits. `none` is allowed only in the contract's
explicit predecessor absence positions, never as a finding or decision
`first_rel`.

Compare validated dates lexically. On the same date, absence of a suffix sorts
before every positive suffix; compare two suffixes first by digit count, then
lexically when lengths match. Do not convert suffixes to machine integers,
floats or Python integers. Suffix length is bounded by proof input bytes, not
int64. Use this one comparison for every proof occurrence and predecessor order;
unchecked `stage.CompareRel`/`strconv.Atoi` and `corpus_rules.rel_order` do not
provide this contract.

A finding's `first_rel` must not follow its authenticated file's release. The
predecessor release must precede the current release. A newly fired schema 3
finding inherits only from the same verified predecessor key with identical
fingerprint and semantics; otherwise it starts at the current release. A carry
preserves those three occurrence fields. Never inherit from a gone key, rewrite
a schema 2 key, or infer an occurrence from an unmatched decision.

The six-detector historical profile may transition directly to the nine-detector
profile; current OCR/tree findings have no occurrence to inherit from missing
historical detectors. A historical carried-info claim transitions to schema 3
carried-review without resetting its occurrence. Observe-to-enforce refreshes
migrated severity without changing identity or occurrence. Invalid transitions
fail the proof; they never become an empty predecessor or a schema downgrade.

## Numeric bounds

This profile supports 64-bit Go readers. The common maximum is signed int64
`9223372036854775807`, also the supported Go `int` maximum used by
[`ocr_label_observe.go`](../../apps/corpus/internal/stage/evidence/ocr_label_observe.go)
and the OCR input structs. A 32-bit reader must refuse this profile rather than
silently lower the limit.

Claim sentence ordinal strings range from `"0"` to that maximum. OCR page and
item ordinal strings range from `"1"` to that maximum. Require ASCII decimal
strings with no sign, whitespace, decimal point, exponent or leading zeroes,
except the single `"0"` for a claim. Compare length/lexical value against the
maximum before any integer conversion. JSON numbers are invalid in these string
slots. Producer checks still bind OCR pages to page count and item ordinals to
their contiguous per-page/kind sequence; V cannot replay absent OCR inputs.

All adjacent JSON integer fields use exact integer tokens: counts admit
`0|[1-9][0-9]*`; positive semantics admit `[1-9][0-9]*`, then the int64 bound
and profile-specific value. Reject `-0`, floats, exponents and booleans. Schema,
version and dependency-contract numbers also require their exact admitted
values; never accept an equivalent float or string. Existing C/O review sample
bounds remain in the knowledge validator. Release suffixes remain decimal
strings with the separate arbitrary-length comparison above.

## Shared Go/Python fixture vectors

Both validators must consume the same vectors below at the ordinal parser,
release-name/order helper and historical finding gate. Expand every field type
mutation across open/accepted and fired/carried cases; include missing, null,
boolean, number, string, array and object alternatives wherever the declared
type differs. Mutate count entries, unmatched decisions and key lists too. Test
schema 2 to 3, schema 3 observe to enforce, and an empty current inventory with
a nonempty predecessor. Repeat the order test with a 5000-digit all-nine suffix
against a 5001-digit suffix of one followed by 5000 zeroes; expect -1. This
catches Python's decimal-conversion limit as well as Go integer overflow. These
are design fixtures, not an enabled reader.

`ordinals` rows are `[value, claim_allowed, ocr_allowed]`. `counts` rows hold
`[raw_JSON_token, allowed]` so formatting cannot erase float/exponent cases.
`releases` rows hold `[value, allowed]`; `order` rows hold
`[left,right,result]`. `historical` rows hold
`[detector,status,carried,severity,allowed]`, with all unlisted finding fields
valid and bound to the selected historical profile.

```json
{
  "ordinals": [
    ["0", true, false],
    ["1", true, true],
    ["9223372036854775807", true, true],
    ["9223372036854775808", false, false],
    ["-1", false, false],
    ["01", false, false],
    ["+1", false, false],
    ["1.0", false, false],
    ["1e0", false, false],
    [" 1", false, false],
    ["١", false, false],
    [1, false, false],
    [true, false, false],
    [null, false, false]
  ],
  "counts": [
    ["0", true],
    ["9223372036854775807", true],
    ["9223372036854775808", false],
    ["-1", false],
    ["-0", false],
    ["1.0", false],
    ["1e0", false],
    ["true", false],
    ["\"1\"", false],
    ["null", false]
  ],
  "releases": [
    ["00010101", true],
    ["99991231_1", true],
    ["20000229", true],
    ["19000229", false],
    ["20990229", false],
    ["00000101", false],
    ["20990101_0", false],
    ["20990101_01", false],
    ["20990101_1", true],
    ["20990101_9223372036854775808", true],
    ["20991301", false],
    ["20990101_+1", false],
    ["none", false],
    [20990101, false],
    [null, false]
  ],
  "order": [
    ["20990101", "20990101_1", -1],
    ["20990101_9", "20990101_10", -1],
    ["20990101_9223372036854775807", "20990101_9223372036854775808", -1],
    ["20990101_99999999999999999999", "20990101_100000000000000000000", -1],
    ["20990101_9223372036854775808", "20990101_9223372036854775808", 0],
    ["20990102", "20990101_99999999999999999999", 1]
  ],
  "historical": [
    ["unmatched_operative_claim", "accepted", true, "info", true],
    ["unmatched_operative_claim", "accepted", true, "review", true],
    ["unmatched_operative_claim", "open", false, "info", true],
    ["unmatched_operative_claim", "accepted", 1, "info", false],
    ["unmatched_operative_claim", "accepted", "true", "info", false],
    ["unmatched_operative_claim", "accepted", null, "info", false],
    ["unmatched_operative_claim", "accepted", true, null, false],
    ["unmatched_operative_claim", "accepted", true, true, false],
    ["unmatched_operative_claim", "accepted", true, "blocking", false],
    ["raw_field_not_normalized", "accepted", true, "review", false],
    ["external_report", "accepted", true, "review", true],
    ["external_report", "accepted", true, "info", false],
    ["external_report", "unknown", true, "review", false],
    ["external_report", false, true, "review", false]
  ]
}
```
