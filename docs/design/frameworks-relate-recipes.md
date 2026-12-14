# Framework relate recipes

An edge artifact's sealed `relate` recipe selects its decoder. Bind the recipe
version to its exact schema parameter and verify both before decoding. Refuse
unknown versions and mismatched pairs.

| Relate recipe | Edge schema | Shape                                                                                   |
| ------------- | ----------- | --------------------------------------------------------------------------------------- |
| 4             | `edges/1`   | Original framework mappings and evidence                                                |
| 5             | `edges/2`   | [Typed edges and evidence](frameworks-links.md#relate-and-schema-version-2)             |
| 6             | `edges/3`   | Typed edges with [evidence provenance](frameworks-links.md#mapping-evidence-provenance) |

Keep the recipe 4 decoder and resume validation. Read recipe 5 artifacts with
their own shape. New runs write recipe 6 with `edges/3`. Require `text_source`
on each recipe 6 evidence object, including explicit null for non-OCR evidence.
Older artifacts carry their original evidence without OCR provenance. Never
infer a label from either endpoint. Resume validates saved artifacts using their
sealed recipes. To build a release from an older run, follow the
[build resume rules](frameworks-build.md#runs-resume-and-failure).

The proposed
[per-file approval rollout](frameworks-source-approval.md#proof-and-rollout)
adds recipe 7 readers first while recipe 6 remains the default. The source
registry and this default change together only after the compatible serving
image's host release floor is confirmed.

## Benchmark rollout

After the registry 2 and recipe 7 cutover, propose recipe 8 with `edges/3`. Keep
recipe 7 parameters including `mapping_approval: file/1` and require
`benchmark_controls: reviewed/1`. Only this pair admits the
[benchmark source](frameworks-links.md#benchmark-to-controls). Earlier recipes
reject the new parameter and source. Keep old signed releases and frozen runs on
their original decoders. No DDL or downstream shape changes.

Ship registry 2 and recipe 8 readers in artifact validation, load, serving,
restored evaluation and release verification first. Test reading both recipes
while the writer still selects 7. Deploy the compatible image and verify the
host release floor at or above its sequence. Only then select 8 for new runs and
include approved keys in a fresh snapshot. Never upgrade a saved run in place.
Verify absent keys, wrong recipe pairs and rejected evidence as well as
byte-identical reduced files after private text mutation.

## Synthetic acceptance

Resume a saved run with relate recipe 4 and verify its `edges/1` artifact is
accepted without rewriting it. Read `edges/2` with recipe 5. Refuse recipe 6
with a mismatched schema and an otherwise valid `edges/3` row when its evidence
omits `text_source`. Test explicit null for a reviewed law quote and workbook
text, and the appropriate label for Vision and corrected OCR evidence. Check
that serving emits the label only with evidence readable by the caller.
