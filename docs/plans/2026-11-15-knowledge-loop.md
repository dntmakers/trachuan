# Findings and reviewed knowledge plan (Plan 16)

**Goal:** the corpus write path opens findings from registered detectors, applies reviewed knowledge down to provisions and relations under one validator, and every release ships `findings.json`, `identity.jsonl` and `changes.jsonl` compared with the previous release. The detector registry, evidence stage, cross-signal detectors, validator, outside reports, signed evidence, warning evaluator and the first reviewed claims have landed.

**Spec:** [ADR 0017](../adr/0017-findings-and-reviewed-knowledge.md), [knowledge loop](../design/knowledge-loop.md), [gap finding migration](../design/gap-finding-migration.md), [gap observation contract](../design/gap-observation-contract.md). Standing rules: no model and no network at build; existing gap kinds keep their names.

## Remaining

- [ ] Triage the remaining finding classes (partial, normalization, waived and OCR queues) against the current signed release, keeping existing reviewed entries; discard historical counts.
- [ ] Choose and run the named gap migrations: convert accepted gaps to reviewed decisions and publish matching release evidence (policy readers landed; writers follow the release floor order).
