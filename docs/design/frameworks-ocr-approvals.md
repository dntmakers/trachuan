# Framework OCR parser approvals

An OCR page parser takes only the exact reading approved in private review. The
OCR selector still chooses the newest eligible correction or Vision using its
[existing rules](frameworks-ocr-corrections.md#re-check-selection-and-replay).

## Private file

The owner versions `FRAMEWORKS_SOURCE_DIR/trachuan/ocr-approvals.yaml` in the
private source repository. Follow the
[private parser acceptance sequence](frameworks-parsers.md#private-acceptance-before-enabling-a-parser)
and copy `code`, `version`, `pdf_sha256` and `pages_sha256` from the admitted
private [acceptance decision](frameworks-ocr-acceptance.md) for the reading
reviewed. Repeat the private review before replacing an entry for a changed
reading. The private baseline records the reviewed parser output for regression
checks. The approval binds its input.

Use the [waiver file rules](frameworks-ocr-waivers.md#file-and-finding-identity)
for closed UTF-8 YAML. Use a checked regular file of at most 16 MiB. The root
requires `schema_version` (integer `1`) and `approvals` (list, `[]` if empty).
Each entry requires exactly `code`, `version`, `pdf_sha256` and `pages_sha256`,
all strings. Validate the whole file against the full registry before checking
coverage. Each exact `(code, version)` must be known and unique, and both hashes
must be 64 lowercase hex characters. Malformed or unreadable inputs fail the
step. An absent file supplies no approvals.

## Parser input

Keep the selected reading's verified pages and proved digest together through
the existing OCR gate. Use the Vision manifest's `pages.jsonl` file reference
SHA-256 for Vision, or the proved correction manifest's `pages_sha256` for a
correction. These digests cover the exact canonical page stream including line
endings. One function turns a gate-admitted reading into parser input. It
requires an exact match on edition, registered PDF SHA-256 and proved page
stream digest before returning one unchanged text string per physical page in
order, including blank pages.

Use this function when build parse, replay or a local edition, edges or title
command requests OCR parser input, including title import and check. Build
provenance uses the same decision. Validate the whole file before looking up
coverage for an in-scope OCR page parser. Capture verifies the
[sealed reading and proof](frameworks-ocr-correction-replay.md#verify-from-vision-up)
upstream of this function. The
[acceptance command](frameworks-ocr-acceptance.md) also resolves the reading
upstream of parser input.

A missing or mismatched approval blocks the edition after selection. Keep the
selected reading and its proof, even when an older reading has approval. The
snapshot can seal an edition whose selected reading lacks approval. A proof or
snapshot integrity failure still fails the step. Missing approval is a readiness
gap under
[parse gate and gap propagation](frameworks-ocr-freeze.md#parse-gate-and-gap-propagation).
The gate returns `Admitted=false` with no parser pages. Build emits the existing
`ocr_blocked` gap, which blocks signing.

## Snapshot and rollout

Use snapshot 4 and parse 7 for any new run with an OCR page parser, including
Vision-only runs. Snapshot 4 freezes the exact approval file at
`trachuan/ocr-approvals.yaml` and binds it in the manifest. The input key is
required, with the file SHA-256 when present and null when absent. When present,
record the same digest in outputs. Capture validates the bytes it seals. Replay
reads only the hash-verified frozen bytes. Snapshot 4 retains
`parameters.ocr_selection: 2` and version 2 selection rows.

Parse 7 applies the approval check to the sealed selection and keeps
`parameters.ocr_gate: 2`, `parameters.ocr_waivers: 1` and the existing catalog
shape. Each parser binding keeps its ID, revision, source fingerprint and
capabilities. The parse manifest binds the approval through the snapshot
manifest hash. Frameworks database schema 2 keeps its
[existing provenance](frameworks-build.md#ocr-provenance).

No release used snapshot 4 or parse 7 and no OCR edition was enabled before this
change, so amend the 4/7 pair in place. The 2/5 and 3/6 readers retain their
original shapes and gate behavior. Resume and replay refuse a snapshot 4
manifest that lacks the approval input key. Deploy the amended readers before
enabling an OCR parser. Rebuild from `snapshot` or start a new release ID to
pick up changed approvals or to replace a pre-change 4/7 snapshot.

## Synthetic acceptance

- Use invented editions. Parse approved Vision and corrected readings. Check
  that sealed replay, build and local parser callers agree.
- For each of Vision registry v1 and v2, start a build with one OCR page parser
  and a reading that passes the OCR gate. Select 4/7, reopen the snapshot and
  emit `ocr_blocked` without approval. Read existing 2/5 and 3/6 fixtures
  without the approval key. Refuse an old snapshot 4 manifest without the key on
  both resume and replay.
- Block the edition for an absent file or entry, a different registered edition,
  a different PDF digest or a different page stream digest. Verify the empty
  catalog, `ocr_blocked` gap and existing signing refusal.
- Fail the step for a malformed file, including malformed entries outside the
  requested scope. Ignore coverage for a known parser-less edition.
- Select a newer gate-passing correction and block until the owner replaces the
  entry. Replay the first snapshot offline with its sealed approval even after
  changing the live file. See the
  [acceptance command tests](frameworks-ocr-acceptance.md#synthetic-acceptance).
