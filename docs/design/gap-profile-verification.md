# Gap profile verification

The [wire profile](gap-detector-profile.md) owns exact detector specifications
and registry hashes. This note owns eligible evidence recipes, finding wire
values and predecessor validation for that profile.

## Eligible recipes and pins

Only `extract_record_contract = "detector-inputs/1"` is eligible. The profile
contains all eight cross-signal detectors and `knowledge_stale`; a legacy
extract recipe or a reduced detector set needs a separate reviewed profile.

Let `D` be the mode's bare effective detector digest, `S` the compact JSON array
of its nine specifications in the wire profile's field/array order, and `P` the
prefixed canonical policy hash from the observation contract. The eligible
recipe is exactly:

```text
RecipeHash("evidence", "3", D, S,
 "findings.json/3,identity.jsonl/1,changes.jsonl/1",
 "tree-transcription-divergence/1:5*min<3*max",
 "knowledge-stale-observation/1", P)
```

[`stage.RecipeHash`](../../apps/corpus/internal/stage/types.go) hashes the UTF-8
arguments joined by one NUL, with no trailing NUL. It returns bare lowercase
SHA-256. No report or artifact output hash enters this recipe. Historical v2
retains its existing preimage and bytes; v3 does not replace a frozen v2 recipe.

| Mode      | Eligible evidence recipe SHA-256                                   |
| --------- | ------------------------------------------------------------------ |
| `observe` | `33319f4677b884ad4af6f9086581c2d99401f2ac1e5abf60402ff46c303dd6f8` |
| `enforce` | `0e4627b4a6e81ff2ea8692f4b2a0aa6b4a55bd83b508e0c9d5b64474fbb50d6d` |

Implement the reviewed compiled profile table in
`apps/corpus/internal/detector/gap_profile.go`, shared by Go build, evidence and
release-row, and pin the same table in `deploy/github/corpus_gap_policy.py`.
These compiled pins authorize eligibility. A build record, snapshot, findings
file or supplied digest cannot add an eligible recipe.

Require `build.gap_contract.evidence_recipe_sha256` to equal the mode's pin and
require `findings.bindings.evidence_recipe_sha256` to equal `"sha256:"` plus
that bare build value. Go also requires equality with the frozen
`snapshot.Recipes["evidence"]` and the verified done evidence artifact's recipe.
Upload and first signing compare against the verified build and compiled Python
pin without a snapshot upload. Missing or differing values refuse every path.
Keep the refusal guards until those pins and the complete validators exist.

## Findings

The specification's `discriminator` names a rule; each finding carries that
rule's value. The following mapping is exact, including empty strings. Subject
fields follow the [typed subject contract](knowledge-loop.md#findings), in the
listed order, with no normalization or omitted field.

| Detector                            | `subject.type` | `subject.fields`                                 | Finding `discriminator` |
| ----------------------------------- | -------------- | ------------------------------------------------ | ----------------------- |
| `external_report`                   | `"report"`     | `[origin,origin_id]`                             | `"none"`                |
| `knowledge_stale`                   | `"stage_item"` | `["build",target_key]`                           | exact gap detail        |
| `ocr_label_item_outside_labels`     | `"check_item"` | `[document_key,item_kind,page,ordinal]`          | `""`                    |
| `partial_without_provision_effect`  | `"document"`   | `[document_key]`                                 | `""`                    |
| `raw_field_not_normalized`          | `"document"`   | `[document_key]`                                 | `"number"` or `"title"` |
| `relation_kind_disagreement`        | `"relation"`   | `[source_key,target_key,text_kind]`              | `""`                    |
| `tree_transcription_divergence`     | `"document"`   | `[document_key]`                                 | `""`                    |
| `unmatched_operative_claim`         | `"claim"`      | `[document_key,article_anchor,sentence_ordinal]` | `""`                    |
| `waived_document_without_relations` | `"document"`   | `[document_key]`                                 | `""`                    |

Every subject field is a nonempty string. Ordinal/page fields follow the
[shared 64-bit wire bounds](gap-finding-validation.md#numeric-bounds).
`item_kind` is `"document_number"` or `"article_label"`. Apply the
[complete field-type checks](gap-finding-validation.md#closed-objects-and-field-types)
before any status or decision branch.

`external_report` preserves the semantics-1 literal `"none"` emitted by
[`cross_report.go`](../../apps/corpus/internal/stage/evidence/cross_report.go)
and pinned by
[`reports_test.go`](../../apps/corpus/internal/stage/evidence/reports_test.go).
Every other specification with discriminator rule `"none"` emits `""`, as its
existing emitter does. Never rewrite either value before hashing a key or
matching a predecessor. `raw_field_not_normalized` uses the field name;
`knowledge_stale` uses the
[exact migrated detail](gap-observation-contract.md#frozen-inventory-findings-and-export).
The key is `H([detector,subject.type,subject.fields,discriminator])` with those
actual values.

Count-record severity always equals specification severity. A newly fired
finding uses current specification semantics and severity, with one exception:
`unmatched_operative_claim` emits `"review"` for a fully readable source class
and `"info"` for its incomplete source class, preserving
[`severityOf`](../../apps/corpus/internal/stage/evidence/cross_claim_read.go).
The class is a fingerprint input. V permits exactly those two emitted
severities; without the source input, the class-to-severity choice remains an
authenticated producer assertion. The specification and count record remain
`"review"`.

A carried finding keeps its verified predecessor fingerprint, semantics and
`first_rel`, but takes current specification severity. Thus a carried
`unmatched_operative_claim` is `"review"` even if it previously fired as
`"info"`. Carry never applies to migrated `knowledge_stale`. V checks these
rules separately from newly fired severity, for accepted and open findings.

## Schema 2 predecessor occurrences

Before schema 3 inherits or carries a schema 2 finding, apply the
[complete predecessor wire and occurrence checks](gap-finding-validation.md),
including the historical carried-info exception, signed-manifest release-name
validation and overflow-free suffix order. Every accepted occurrence receives
the same checks. Preserve verified schema 2 keys and occurrence fields verbatim;
refresh carried severity only in the new schema 3 output. Manifest-only
re-signing preserves its historical path without these proof-input validators.

Go and Python share the
[numeric, calendar and legacy-transition vectors](gap-finding-validation.md#shared-gopython-fixture-vectors)
for this boundary.

## Synthetic compatibility check

From the repository root, run this standard-library-only check. It reproduces
both effective registry digests, the migration digest and both recipe pins. The
identity examples cover the historical literal `"none"` and the empty string;
substituting one for the other changes the key and must fail profile matching.
It also runs the shared numeric/calendar/historical vectors and the long-suffix
comparison. All values are synthetic; no product validator is enabled.

````sh
python3 -I - <<'PY'
from datetime import date
import hashlib
import json
from pathlib import Path
import re

profile = Path("docs/design/gap-detector-profile.md").read_text()
verification = Path("docs/design/gap-profile-verification.md").read_text()
specs = json.loads(profile.split("```json\n", 1)[1].split("\n```", 1)[0])
migration = profile.split("```text\n", 1)[1].split("\n```", 1)[0]
compact = lambda value: json.dumps(value, ensure_ascii=False, separators=(",", ":"))
sha = lambda text: hashlib.sha256(text.encode()).hexdigest()
registry = sha(migration)
assert registry == "ef3a7507c746ea923cdfd5d36f220e185242185e610154e36fafdfbe968918b5"
assert [s["id"] for s in specs] == sorted({s["id"] for s in specs})
assert len(specs) == 9
def pinned(doc, mode, digest):
    return any([cell.strip() for cell in row.split("|")[1:3]] ==
               [f"`{mode}`", f"`{digest}`"]
               for row in doc.splitlines() if row.startswith("|"))
for mode, severity in (("observe", "review"), ("enforce", "blocking")):
    next(s for s in specs if s["id"] == "knowledge_stale")["severity"] = severity
    digest = sha(compact({"detectors": specs}))
    policy = "sha256:" + sha(compact([registry, [["knowledge-stale/1", "knowledge_stale", mode]]]))
    parts = ["evidence", "3", digest, compact(specs),
             "findings.json/3,identity.jsonl/1,changes.jsonl/1",
             "tree-transcription-divergence/1:5*min<3*max",
             "knowledge-stale-observation/1", policy]
    recipe = sha("\x00".join(parts))
    assert pinned(profile, mode, digest)
    assert pinned(verification, mode, recipe)
    print(mode, digest, recipe)
examples = [
    ["external_report", "report", ["eval", "case-2099-1"], "none"],
    ["partial_without_provision_effect", "document", ["vn:vbpl:1"], ""],
]
for example in examples:
    changed = example[:-1] + ([""] if example[-1] == "none" else ["none"])
    assert sha(compact(example)) != sha(compact(changed))
    print("identity", compact(example), "sha256:" + sha(compact(example)))
print("migration", registry)
fixture = Path("docs/design/gap-finding-validation.md").read_text()
vectors = json.loads(fixture.split("```json\n", 1)[1].split("\n```", 1)[0])
maximum = "9223372036854775807"
def bounded(value, minimum):
    if type(value) is not str or re.fullmatch(r"0|[1-9][0-9]*", value) is None:
        return False
    if value == "0":
        return minimum == 0
    return (len(value), value) <= (len(maximum), maximum)
def valid_release(value):
    if type(value) is not str or re.fullmatch(r"[0-9]{8}(?:_[1-9][0-9]*)?", value) is None:
        return False
    try:
        date(int(value[:4]), int(value[4:6]), int(value[6:8]))
    except ValueError:
        return False
    return True
def release_order(left, right):
    assert valid_release(left) and valid_release(right)
    def key(value):
        day, _, suffix = value.partition("_")
        return day, len(suffix), suffix
    return (key(left) > key(right)) - (key(left) < key(right))
def historical(detector, status, carried, severity):
    if type(detector) is not str or type(status) is not str or status not in ("open", "accepted"):
        return False
    if type(carried) is not bool or type(severity) is not str:
        return False
    spec = next((s for s in specs if s["id"] == detector and detector != "knowledge_stale"), None)
    allowed = ("review", "info") if detector == "unmatched_operative_claim" else (spec["severity"],) if spec else ()
    return severity in allowed
for value, claim, ocr in vectors["ordinals"]:
    assert bounded(value, 0) == claim and bounded(value, 1) == ocr
for token, allowed in vectors["counts"]:
    json.loads(token)
    assert bounded(token, 0) == allowed
for value, allowed in vectors["releases"]:
    assert valid_release(value) == allowed
for left, right, expected in vectors["order"]:
    assert release_order(left, right) == expected
for detector, status, carried, severity, allowed in vectors["historical"]:
    assert historical(detector, status, carried, severity) == allowed
assert release_order("20990101_" + "9" * 5000, "20990101_1" + "0" * 5000) == -1
assert historical("unmatched_operative_claim", "accepted", True, "info")
assert next(s for s in specs if s["id"] == "unmatched_operative_claim")["severity"] == "review"
print("wire vectors", sum(len(rows) for rows in vectors.values()), "plus long-suffix and legacy-refresh checks")
PY
````
