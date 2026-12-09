# Validity corrections

This note owns how the build corrects document validity when the source is wrong
or silent: automatic rules backed by the document text, a reviewed manual list,
and the evidence both leave. [Build normalization](normalization.md) owns source
status mapping and the consolidated derivation;
[retrieval](retrieval-validity.md#validity-and-evidence) owns eligibility at
query time. The changes ship in corpus schema version 3 per
[scope adoption](scope-adoption.md).

## Problem

Run `vn/20261110_2` returned replaced law as current law, measured on the corpus
database:

- `52/2024/NĐ-CP` (issued 2024-05-15): VBPL says status `CCHL` (not yet in
  force), `effFrom` 2027-07-01. Its Điều 37 says "1. Nghị định này có hiệu lực
  thi hành từ ngày 01 tháng 7 năm 2024. 2. Nghị định này thay thế cho Nghị định
  số 101/2012/NĐ-CP ...; Nghị định số 80/2016/NĐ-CP ... và bãi bỏ Điều 3 của
  Nghị định số 16/2019/NĐ-CP".
- `101/2012/NĐ-CP`: source `CHL` (in force), `effTo` 2027-07-01. It ranks first
  as current law. `80/2016/NĐ-CP`: source `CHL`, no end date.
- `134/2025/QH15`: empty status code, so `unknown` and excluded, although its
  Điều 34 and `effFrom` both say 2026-03-01.
- 55 resolved `replaces` pairs have a started current source and a current
  target; 188 pairs counting `repeals`. 6 non-consolidated documents have an
  empty status code.

Reason for acting: a wrong status hides governing text and promotes the text it
replaced. Reason for caution: a derived status is a legal claim we cannot
adjudicate in general, so every rule fails closed and leaves evidence.

## Layers

Precedence, highest first: manual correction, automatic text rule, source.
`status_basis` records which one decided: `manual_correction`,
`derived_from_text`, `source_status`, `derived_from_consolidated`. Raw source
status and dates are always preserved. A lower layer's result that a higher
layer overrides is kept in the validity evidence.

## Fail-closed principle

Automatic rules apply only to the narrow shapes below. Every other shape changes
nothing and becomes a review entry with a proposed manual correction. Reason:
reading legal effect from text has more variants than a grammar can enumerate;
the grammar's job is to be right when it fires and loud when it does not, and
the manual list carries the rest.

## Text evidence

Automatic rules read only the document's own effect article: a `dieu` whose
heading, NFC and lowercase, equals `hiệu lực thi hành` or `điều khoản thi hành`,
from the run's verified extract artifact. Text inside quotation marks is
ignored. Sentences end at `.`; within a sentence, list items are separated by
`;`, `,` before an instrument, or `và` before an instrument, and every item
inherits the sentence's subject and verb. The subject must be the document
itself (`<loại văn bản> này`, the type equal to the document's own type).

- Commencement sentence: `<subject> có hiệu lực [thi hành] [kể] từ ngày <date>`,
  date spelled (`D tháng M năm YYYY`) or numeric (`D/M/YYYY`).
- Commencement from signing: `<subject> có hiệu lực [thi hành] [kể] từ ngày ký`,
  also with `ban hành` after `ký`. It states no date: the date is the document's
  stored `issue_date`, which is the signing date (owner decision 2026-11-25). A
  document with no issue date has no commencement date and its article is
  unresolved. The date is what the document states, not a finding that it took
  effect then. `sau N ngày kể từ ngày ký` and a date counted from gazette
  publication are not this form and stay unresolved. The form gives no date to a
  document under `hold` or with a date normalization gap: a stored issue date
  known to be wrong is answered by a manual `eff_from` with evidence, or the
  document stays in review.
- Replacement sentence: `<subject> thay thế [cho] <items>` or
  `<subject> bãi bỏ <items>`, also when coordinated in one sentence
  (`thay thế cho A; B và bãi bỏ Điều 3 của C`). A whole item is
  `<loại văn bản> số <number> ngày <date> [của <issuer>] ...`. An item
  introduced by `Điều`, `khoản`, `điểm`, `Chương`, `Mục`, `Phụ lục` or `cụm từ`
  is partial.

The article is usable only when it holds exactly one commencement sentence, that
sentence has no `trừ` exception, the article has no clause-scoped commencement
sentence, and every sentence containing `có hiệu lực`, `thay thế`, `bãi bỏ` or
`hết hiệu lực` parses as one of the forms above. Anything else makes the article
unresolved. The complete Điều 37 of `52/2024/NĐ-CP` is an acceptance fixture:
two whole replacements and one partial repeal.

## Automatic rules

Non-consolidated documents only. Compute in three passes over all documents, so
the result does not depend on traversal order or on a document's latest status:

1. Operative commencement date of every document: the manual correction's
   `eff_from` when one exists; else rule A's date; else the source `eff_from`
   when the usable article states the same date or the document has no usable
   article. A source date that differs from the stated date on a document
   outside rule A is a date conflict: the document has no operative date, makes
   no events and enters the review queue. For commencement from signing the
   check comes before rule A, right after the manual `eff_from`: a source
   `eff_from` that differs from the issue date is a date conflict for every
   document, a rule A candidate included, so a `not_yet` actor never ends its
   target on a date its source contradicts.
2. Replacement events from every document with an operative date.
3. Apply events and conflicts, then the remaining manual fields.

**A. Commencement.** Candidate: source class `not_yet`, or status code and
status name both empty. Conditions: usable article with commencement date D; D
not before the issue date; raw `eff_to` empty; no date or interval normalization
gap on the document; no resolved `amends_supplements`, `suspends`, `replaces` or
`repeals` relation targeting it from any source. Result: `eff_from = D`, class
`in_force,true`, basis `derived_from_text`. Query-time date eligibility still
keeps a future D out of current results. An empty code with a nonempty status
name is never a candidate.

**B. Whole-document replacement event.** For every document with a usable
article and an operative date D, whatever its own status: each whole item is an
event `(actor, target, D)` when its number, document type and stated issue date
all match exactly one corpus document, D is after the target's `eff_from`, and
the issuer is verified: the item states an issuer equal to the target's, or the
normalized number has the form `n/YYYY/<type>-<issuer code>` whose code names
the issuer (`NĐ-CP`, `QH15`, `TT-NHNN`). Apply: the target's `eff_to = D`
(exclusive) with basis `derived_from_text`, unless it already has an earlier
end; the stored status class is not changed. Retrieval's date interval then
keeps the target current until D and not after, so a replacement scheduled for a
future date never hides the predecessor early, and the
[served status](retrieval-validity.md#served-status) reads as expired from D.
Several events on one target use the earliest D. An item that matches no
document or several, lacks a stated date, or lacks a verified issuer produces no
event and a review entry naming the failure. A diagram relation is recorded as
agreement, never required.

**C. Unconfirmed replacement.** A resolved diagram `replaces` relation from a
current, started source to a target whose source class is `in_force` (not
`partial`) sets `validity_conflict` on the target only when the source's effect
article is usable and names the target in no item at all, whole or partial. The
target then keeps its status but is not eligible for the default current list
and appears in the non-current group as unresolved. When the source's article is
unresolved or missing, the relation changes nothing and becomes a review entry
`replaces_unverified` with the article text, so a manual correction can settle
it. A diagram `repeals` relation, or a diagram `replaces` relation to a
`partial` target, only adds a review entry. Reason, measured on `vn/20261110_4`:
the parser read few effect articles (1,081 unresolved), and rule C fired 24
times on unread articles, hiding texts that are only partly replaced, such as
`23/2024/TT-NHNN` and `15/2019/TT-NHNN` (the replacing circular names single
articles). Hiding valid law is as harmful as showing replaced law, so an unread
article is never evidence.

Partial effects never change document status in this release; provision-level
validity is later work.

## Manual corrections

`sources/vn-corrections.yaml` is reviewed input data like the identity map: its
parsed entries are pinned at build planning and the SHA-256 of their canonical
JSON (entries sorted by key, fixed field order) is part of the build input, not
of the frozen source list. A new entry therefore needs only a new build and
evaluation, never a new ingest run. The file must exist; an empty file or YAML
list means no corrections. Each entry:

```yaml
- key: vn:vbpl:167087
  number: 52/2024/NĐ-CP
  set: { status_class: in_force, eff_from: "2024-07-01" }
  eligible: true
  reason: VBPL metadata gives effFrom 2027-07-01
  evidence:
    {
      anchor: "Điều 37 khoản 1",
      quote: "Nghị định này có hiệu lực thi hành từ ngày 01 tháng 7 năm 2024.",
    }
  reviewed: "2026-11-10"
```

`set` may hold `status_class`, `eff_from`, `eff_to`. Optional `eligible` (`true`
or `false`) overrides `validity_conflict` in either direction. Optional
`hold: true` suppresses rules A, B and C for that document as a target. An entry
needs at least one of the three. The build rejects an entry whose key is absent
from the run, whose number does not match the key, whose evidence is neither of
the two accepted forms, or which produces an invalid interval. Evidence has two
forms. In-corpus evidence has `anchor` and `quote`, with optional `key` naming
another present document (such as the replacing text); the build checks that the
quote is a verbatim substring of that provision. External evidence, for an
instrument the corpus does not hold, has `url` and `quote` and no anchor; the
build cannot verify it, so the decision record marks it `external` and the
review file lists it. A quote with neither an anchor nor a URL, or a key without
an anchor, is rejected. Entries apply last and win. The build reports
`correction_redundant` when the source or an automatic rule now gives the same
result and `correction_conflict` when an automatic rule gives a different one.
Reason: the source and our parser both fail in ways we cannot enumerate; a short
reviewed list repairs them without widening the rules.

Source gaps. The list is reviewed against documents the corpus held when each
entry was written, and a later run can lose one of them to the source for a day
(run `vn/20261111_1` lost an evidence document to an HTTP 500 and the whole
build failed). When the entry's own document or its in-corpus evidence document
is in the run's final membership but was not fetched because the source failed
(a `source_unavailable` gap, which includes timeouts), the entry is unverifiable
in this run, not wrong:

- Target missing: the entry is not applied; there is no document to change.
- Evidence document missing: the entry is not applied and its target is marked
  `validity_conflict`, shown in results like every other conflict, so default
  results do not present it as current law on the strength of a source status
  the list says is wrong.

Either case records the build gap `correction_evidence_unavailable` with the
entry key and the missing document, and a line in the review file. The gap is
unaccepted by default, so a release needs the owner to accept it or a later run
to clear it. Every other absence stays a build error, because it means the entry
is wrong or the corpus changed: a document that is not in final membership, a
document missing for any other gap, a number mismatch, an anchor that the
evidence document no longer has, and a quote that is absent from its provision.

The [multiple-source evidence](correction-evidence.md) form lets one entry
support different fields with different sources, applying the whole entry
atomically and retaining one history record per value-bearing source.

## Review queue and evidence

The build writes `validity-review.json` beside the build record: every
unresolved effect article of any non-consolidated document; every date conflict
from pass 1; every skipped rule B item with its identity or timing failure;
every rule A candidate blocked by a relation, date gap or status name; every
rule C conflict; every diagram `repeals` pair with both sides current (a text
repeal names provisions: it is served as a provision warning and enters the
partial review when the target's source class is `partial`; a whole-document
repeal in the effect article reaches rule B); every document left `unknown`;
every correction report; and every document whose source status class is
`partial`, with the documents that act on it by an inbound `repeals`,
`replaces`, `suspends` or `amends_supplements` relation (key, number, kind). A
`partial` document with none of these gets the build coverage gap
`partial_status_unexplained` (detail: the raw status code), primary and relation
context alike; it counts with the other build gaps that release acceptance
requires and changes neither `is_current` nor ranking (228 primary `partial`
documents in `corpus_vn_20261111_4`, 22 without such a relation). Each entry has
keys, numbers, raw status and dates, the sentences read, artifact hashes and,
where the parser has a reading, a proposed manual entry.

Each affected document stores a decision history of at most 8 records, in
application order, the last one deciding: layer (`source`, `A`, `B`, `C`,
`manual`), rule version, values before and after, acting document key and D for
B and C, the relation id for C, provision anchor, quote capped at 400 characters
and extract artifact hash. More than 8 fails the build for that document's
review. Retrieval returns the history with every hit of the document, outside
the relation cap.

## Contracts changed

- [Corpus schema](corpus-schema.md): `status_basis` gains `derived_from_text`
  and `manual_correction`; `document.validity_conflict boolean`; a
  `validity_decision` table. Schema version 3, per
  [scope adoption](scope-adoption.md).
- [Build normalization](normalization.md): the consolidated derivation is
  unchanged and still counts only source-supplied `in_force` or `partial`
  targets; derived and corrected targets do not count in this release.
  `validity_rules_version` joins the build recipe (`validity/4` reads
  commencement from signing; `validity/5` adds
  [multiple-source evidence](correction-evidence.md#implementation-and-proof)
  with one manual history record per value-bearing source; a release built under
  an older version keeps its recipe and evidence) and the corrections file hash
  joins the build input; the shared `normalizer_version` is not bumped, because
  chunk recipes depend on it, so a frozen run is never rebuilt under new rules.
- [Retrieval](retrieval-validity.md#validity-and-evidence): eligibility adds
  "not `validity_conflict`"; the `validity` policy version is bumped; `Validity`
  carries the evidence record.
- [Evaluation](evaluation.md): current-law precision is described as consistency
  with stored status. Add adjudicated validity cases, scored over every primary
  hit, for `52/2024`, `101/2012`, `80/2016`, `134/2025` and `16/2019` (partial
  repeal, stays current), and report returned hits by `status_basis` and by
  conflict kind.
- `sources/vn.yaml`: `TNHL` ("Ngưng hiệu lực") maps to `suspended,false`, with a
  recorded-source fixture for the code and label.

## Bounds, tests and release gate

No network or model at build time; only verified artifacts and resolved
relations. Tests cover each sentence form, quoted text, a clause-scoped date, an
unparsed sentence, staggered effect, commencement from signing (with and without
an issue date, with a source `eff_from` equal to and different from the issue
date, with days added), D before issue, D after `eff_to`, an incoming amendment,
a partial repeal, an ambiguous number, chains (C replaces B replaces A), both
processing orders of a chain, an expired actor, an adverse status name, a
cleared invalid interval, list continuation, every manual entry check, and both
retrieval modes. Before the new baseline is accepted, the primary reviews every
rule B expiry, every rule C conflict and the whole review queue for the run, and
records the counts and the recall cost in the research note. The bulk kinds
(`unresolved_article`, `parsed_text_article`, `unknown`, `repeals_current`) are
model-adjudicated: Codex `gpt-6-astra` checks each parser proposal against the
quoted sentences, only unambiguous ones become manual entries, and the primary
reads a 10 percent sample before they are accepted (coordinator decision
2026-11-15).
