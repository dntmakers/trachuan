# Text component body dispatch

Proposed selected/emitted-source rule for [text components](text-components.md).
[Membership](text-component-membership.md) chooses whether to extract, diagnose
absence or record an inactive registration before this body dispatch runs.

## Selected and emitted sources

Only the opted-in component contract adds required top-level
`text.json.selected_text_source`, a non-null string: `none`, `source_tree`,
`html_transcription` or `ocr`. It is the verified choice before provision
extraction, including `none` for a present fetch with no usable selection or a
genuine absent-fetch diagnostic. No legacy or `detector-inputs/1` writer gains
this field. Bind the dispatch rule in the component extract/body recipes; never
relabel an artifact from another frozen recipe. Inactive terminal diagnostics
have no artifact and therefore no selected-source field.

`body.json.text_source` and `components.body.text_source` describe emitted
provisions; top-level `text_source` remains aggregate. Keep the closed
`body.json` field set unchanged. With emitted nodes, the body source equals
`selected_text_source`. With zero nodes it is `none` and completeness is false.
A selected `none` can never emit nodes. A selected file that emits nothing keeps
its identity and original ordered extraction gaps, including `no_tree`; it is
not a new `needs_ocr` or `no_text_source` selection. Never try another body
source or serve an appendix after an empty result.

Source-specific `text.json` payloads follow selection even when emitted source
is `none`. HTML/OCR retains existing `file_name`, `sha256`, `paragraphs`,
`scopes`, `counts`, `provisions` and any existing `tree` value. OCR also retains
`engine_id`, `text_sha256`, `checker_id`, `result_sha256`, `flagged` and
applicable `waiver`. Keep existing types and omission/null rules; add no raw
transcript field. A selected tree retains its existing tree payload rules. A
present selected `none` retains its original selection `gap`, including
checked-but-withheld OCR behavior. Absent-fetch diagnostics omit `gap` and all
source-specific payloads under their separate diagnostic contract. `no_tree`
from a selected-empty parse belongs in the body report, never a fabricated
selection `gap`.

Derive the body input trace from the original selection. Decode both copies of
`detector_inputs` against verified `selected_text_source`, not emitted or
aggregate source. Preserve checked and measured observations unchanged,
including on empty output. Body decoding receives that source as verified
context; the body hash still comes directly from stored canonical bytes.

Planning keeps its existing selection boundary and unchanged
`selectionInputHash`/`observationInputHash` helpers. Add no extraction to
predict whether a chosen input emits nodes. In today's tree path the chooser
requires nonempty nodes and `extractTree` emits every node, so a successful
selected tree cannot become empty. An empty tree follows ordinary fallback
selection. `ErrTreeTooLarge` keeps terminal `tree_too_large` with no artifact.
Apply the same outcome rule if a recipe can legitimately select and extract an
empty tree.

## Oversized selected HTML

Preserve `selection.go:selectFiles` read-versus-not-read semantics. When
declared `DocumentFile.Size` or verified actual member length exceeds
`50_000_000`, it selects HTML with `tooLarge` before `os.ReadFile` or
`trace.textRead`. Its trace entry keeps `content_sha256: null`; hashing a
manifest must not claim extraction read the transcription. `fields.Name`,
`fields.SHA256` and `fields.Size` retain the exact consulted source-record
values. Do not replace declared size with actual size or invent a new field in
that source record.

For this selected-unread case, `component_text.go:validateSelectedBodyMember`
permits null only with independently verified selected name/hash membership and
the same oversize condition. Bind the actual byte identity through the verified
fetch manifest, lineage digest and `fields.SHA256`; verify declared size against
the decoded fetch record and actual length against the verified member. Either
size can trigger the existing branch, even when the other is below the cap. Do
not trust a stored `text_limit` claim or an unchecked size. Counting or
streaming verification must respect existing bounds and never load the oversized
member into extraction memory.

The producer derives the existing empty result with ordered `text_limit`, then
`no_tree`, and the existing parse payload, including its null arrays and zero
counts. A selected transcription actually read under the cap requires its
verified non-null `content_sha256`; it cannot use this exception. Keep all other
trace roles and legacy/v1 bytes unchanged.

## Independent producer proof

`stage/extract` owns fresh publication, `VerifyReuse` and concurrent adoption.
Its `resolveFrozenV1` / `prepareComponentAdmission` paths independently verify
selection precedence, fetch inputs, frozen OCR text/check, waiver and detector
observations. These checks use consulted bytes, never an artifact's claims.
Match `selected_text_source` to that verified choice before payload or lineage
checks. A non-`none` selection claiming emitted `none` needs a derived zero-node
result from the pinned parser or verified size/limit branch. Compare its exact
body gaps and selected-source parse payload; matching hashes or an empty stored
node array do not prove emptiness.

Use one body-materialization helper in extract for processing and this
exceptional admission path. Pass its derived empty result with the verified
selection/input bindings to the producer validator in `stage/fetch`; never
accept a caller's empty bool as evidence. Processing passes its existing result
without parsing twice. Reuse invokes the helper only for the claimed non-`none`
to `none` transition and shares any already derived result. Ordinary nonempty
reuse keeps existing selection/observation checks without another full
extraction. Planning does no additional extraction.

The producer proof is not required from
[consumers of committed extract items](text-component-admission.md#producer-and-committed-reader-boundaries).
Those readers validate admitted bytes and lineage without importing extract,
opening `ocrstore`, selecting newer checks or reapplying live waivers. Hashing
stored `body.json` never reruns body extraction. Keep existing parse/limit gaps
with their exact order/details. Selection, I/O, integrity, cancellation and
unsupported failures keep their existing failure/retry/gap behavior; no terminal
failure becomes successful empty output or publishes partial rows.

## Revised reader floor

The pre-`selected_text_source` component artifact reader rejects this field and
selected/emitted mismatch. Its earlier bridge baseline is insufficient even when
schema-11 database/server readers are compatible. Before writing the revised
shape, ship artifact, producer-admission, downstream and evidence readers that
support this rule, then raise and confirm the
[reader floor](release-floor.md#contract-rollout) to that revised baseline.
Include every still-eligible recovery reader and local replay binary. A mere
schema-11 capability or earlier component-reader image does not pass the gate.

The checked-in `docx-appendices/1` recipe and fixtures define the compatibility
baseline. Readers preserve that interpretation. Revised writes declare
`docx-appendices/2` in the frozen snapshot and bind the extract recipe to it.
Its `extract-body-record/2` body recipe has SHA-256
`6734d742c82587dc7a470926a563e3ee013dde0da6aa7c2ebe64a521821b0ccf`. Dispatch
both revisions by the frozen contract and recipe. Enabling revised writes
requires a confirmed reader floor for `/2`.

## Regression matrix

| Case                                   | Required proof                                                                                                                       |
| -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Selected HTML parses to zero           | Frozen selected hash/payload, emitted `none`, original ordered gaps; process/reuse/adoption agree                                    |
| HTML declared or actual size above cap | No transcription read, null trace digest, verified name/hash and both size values; original limit/no-tree outcome                    |
| HTML read under cap                    | Verified non-null trace digest; reject the unread exception                                                                          |
| Checked OCR emits zero                 | Keep all selected identities, waiver and checked observation; reject a null check digest                                             |
| Present selection `none`               | Keep original gap and withheld-check observation; no fallback source                                                                 |
| True absent fetch                      | No selection gap/payload; exact diagnostic record and absence digest                                                                 |
| Selected tree                          | Nonempty selection emits nodes; forged zero rejected; tree-limit terminal stays artifact-free                                        |
| Forged empty result                    | Reparse verified inputs; reject nonempty derivation, swapped sources, dropped gap or changed payload                                 |
| Normal nonempty result                 | No second producer extraction and no downstream extraction/store access                                                              |
| Measured HTML / waived OCR empty       | Preserve evidence results and counts under the [selected-source evidence rule](text-component-admission.md#evidence-after-admission) |
| Revised writer / old bridge reader     | Refuse write/recovery below revised floor; retain frozen old versions and exact legacy/v1 bytes                                      |

Pin call counts and original input/record bytes across plan, process, cache
reuse and concurrent adoption. Cover transport/read/integrity errors,
cancellation and unsupported formats without converting failures to diagnostics.
Downstream tests must run with no extract materializer, OCR store, waiver file
or credentials.
