# Classification plan (Plan 8)

**Goal:** every primary article in the release carries subject nodes: seeds from the 2023 codification package, inheritance through consolidations, then an LLM layer for the rest, gated by the floors in [taxonomy](../design/taxonomy.md#evaluation-gate). Seeds, inheritance code, the request and result store, the OpenAI Batch adapter, the trials and the published classification set have landed; ADR 0004 History records the decisions.

**Spec:** [classification results](../design/classification-results.md), [taxonomy](../design/taxonomy.md), [batch submissions](../design/batch-submissions.md), [classification trial reuse](../design/classification-trial-reuse.md), [classification trial selection](../design/classification-trial-selection.md). The spec wins over this plan.

**Paid calls:** standing approval for both keys (owner, 2026-11-22). Pass `ANTHROPIC_API_KEY` from `~/.config/claude-api-keys.env` or `OPENAI_API_KEY` from `~/.config/openai-api-keys.env` per command; never export them or switch keys while a batch is in flight. Admission, reserves and settlement follow classification results.

## Remaining

- [ ] Implement the reviewed reuse index, admission, replay and selector contracts (trial reuse and trial selection) before another paid round.
- [ ] Wire the existing OpenAI adapter into the workshop runner (`cli/classify_run.go` still builds only the Anthropic client) with provider-isolated admission and recovery.
- [ ] Verify the inheritance reference against the current population and freeze an independent eligible reference; inherited serving stays fail-closed until its gate passes. Broader correspondence than same-anchor equal headings (build/inheritance_match.go) needs that reference data or a reviewed decision.
