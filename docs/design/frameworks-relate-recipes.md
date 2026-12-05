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

## Synthetic acceptance

Resume a saved run with relate recipe 4 and verify its `edges/1` artifact is
accepted without rewriting it. Read `edges/2` with recipe 5. Refuse recipe 6
with a mismatched schema and an otherwise valid `edges/3` row when its evidence
omits `text_source`. Test explicit null for a reviewed law quote and workbook
text, and the appropriate label for Vision and corrected OCR evidence. Check
that serving emits the label only with evidence readable by the caller.
