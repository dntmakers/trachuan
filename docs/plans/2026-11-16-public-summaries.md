# Public document summaries plan (Plan 19)

**Goal:** visitors without an account read a document's identity, status, outline and approved chapter and article titles at `/vn/documents/{key}/summary`; reading the full text still needs an account ([ADR 0005](../adr/0005-google-login-and-embedded-oauth.md), History 2026-11-16). Corpus, server and web support have landed behind `SERVER_PUBLIC_SUMMARIES`.

**Spec:** [public document summaries](../design/web-public-documents.md), [serving public summaries](../design/web-public-documents-serving.md), [budgets](../design/budgets-host.md). Every stage moves the account boundary, so each change gets the adversarial pass.

## Remaining (blocked: the A1 acceptance window)

- [ ] Review and approve headings for the release chosen for enablement (`sources/vn-heading-reviews.yaml`).
- [ ] Add live home-sample traffic (`/api/v1/public/sample`) to load phase D.
- [ ] Run local and A1 capacity acceptance and record the measured results in budgets.
- [ ] Deploy `SERVER_PUBLIC_SUMMARIES=true` after acceptance passes.
