# Control frameworks plan (Plan 15)

**Goal:** the framework corpus kind of ADR 0016 serves every held edition to entitled emails in production (`SERVER_FRAMEWORKS=entitled`, live), with the owner's email as the only entitlement; reduced records for every account follow the licence terms review. Registry, parsers, OCR, export, signing, typed links and entitled serving have landed.

**Spec:** [ADR 0016](../adr/0016-control-frameworks-corpus.md), [frameworks](../design/frameworks.md), [frameworks access](../design/frameworks-access.md), [admin portal delivery](../design/admin-portal-delivery.md). Standing rules: no licensed text in Git, fixtures, logs, reports or PR bodies; fixtures are invented frameworks; OCR outcomes stay private; Antigravity never receives licensed material.

## Remaining

- [ ] Close the release acceptance from the existing release record: active registry coverage, titles, memory, and the owner's entitled and non-entitled account checks (owner identity needed for the account check).
- [ ] Finish the admin portal slices in admin-portal-delivery.md: pages, app wiring, provisioning, policy, install, release, browser and connector checks, enablement.
- [ ] Finish the named control-to-law mapping coverage still missing from current data.
- [ ] sc365 import and feedback on the reduced export (blocked: consumer access and rollout).
- [ ] Publisher licence review and the commercial title decision before any wider visibility (blocked: owner decision).
- [ ] Enable the standalone installer deploy lock in the release after the updater starts passing its lock descriptor.
