# Framework relate recipes

An edge artifact's sealed `relate` recipe selects its decoder. Bind the recipe
version to its exact schema parameter and verify both before decoding. Refuse
unknown versions and mismatched pairs.

| Relate recipe | Edge schema | Shape                                                                                   |
| ------------- | ----------- | --------------------------------------------------------------------------------------- |
| 4             | `edges/1`   | Original framework mappings and evidence                                                |
| 5             | `edges/2`   | [Typed edges and evidence](frameworks-links.md#relate-and-schema-version-1)             |
| 6             | `edges/3`   | Typed edges with [evidence provenance](frameworks-links.md#mapping-evidence-provenance) |

Keep the recipe 4 decoder and its existing validation and resume behavior. Read
recipe 5 artifacts with their own shape. Recipe 6 requires the provenance field
on each evidence object, including explicit null for non-OCR evidence. For old
artifacts use their native evidence and leave OCR provenance absent. Never infer
a label from either endpoint. A new writer of `edges/3` uses recipe 6.
Rebuilding an old run to add provenance starts from `relate` or an earlier
changed step. Resuming an old run uses its sealed artifact recipes.

## Synthetic acceptance

Resume a saved run with relate recipe 4 and verify its `edges/1` artifact is
accepted without rewriting it. Read `edges/2` with recipe 5. Refuse recipe 6
with a mismatched schema and an otherwise valid `edges/3` row when its evidence
omits `text_source`. Test explicit null for a reviewed law quote and workbook
text, and the appropriate label for Vision and corrected OCR evidence. Check
that serving emits the label only with evidence readable by the caller.
