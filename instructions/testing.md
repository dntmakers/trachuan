# Testing and evidence

|Layer|When|Command|
|-|-|-|
|Static|before every push|`make pre-push` ([checks](../scripts/pre-push.sh))|
|Unit|every push|`make test`|
|Integration with PostgreSQL|every push|`make test-integration` (native PostgreSQL from `make services-up`)|
|Corpus evaluation|before publishing a corpus|Use the staged `eval` report and signed upload gate in [the corpus release runbook](../docs/runbooks/release-restore.md#release-a-corpus); [ADR 0010](../docs/adr/0010-retrieval-evaluation-for-agents.md) owns the gates and targets.|
|End-to-end|pull requests when the changed paths require it|`make e2e` starts and tears down the local stack, running Go flow tests and Playwright. CI sets `SERVER_PUBLIC_SUMMARIES=true` for summary specs.|

Rules: write the failing test first; observe the failure before the fix. A report claims only checks that ran and shows failures with output. Reviewers read the primary's check output and the exact-commit CI run; they do not run checks. Never lower an evaluation gate or target, or edit golden cases, to admit a change; add a new case and record why. An ADR History entry may revise a gate or target when it records the measured evidence and the trade-off for agents; a change made only so a release passes is not such a revision.

- Tests synchronize on events or observed state, never on elapsed real time; inject clocks, limiters and backoffs. A hang guard comes only from `internal/testwait`, bounded by the test binary's deadline. Wall-clock bounds and waits (`context.WithTimeout`, `WithDeadline`, `time.After`, `AfterFunc`, `NewTimer`, `Sleep`) are refused in `_test.go` files by the forbidigo rule in `.golangci.yml`, which `make pre-push` runs for every test build tag on linux/arm64 and darwin/arm64; a test whose subject is a timer, a deliberate delay inside a fake, or a negative window that can only miss a defect keeps `//nolint:forbidigo` with its reason. A manual deadline built from `time.Now`, `Since` or `Until` comparisons is not linted, because timestamp assertions use the same calls; reviewers check for it. A complexity guard (bounded work on hostile or large input) counts work where the code exposes a counter; otherwise it keeps a wall-clock bound of at least 100 times the measured time, and its name ends in `HasBoundedComplexity`.
- Integration tests share one dev server per package and clone the template database.
- Proofs run under 60 seconds using the timing knobs; the proof package's budget helper measures each proof and owns its `t.Parallel()` call.
- CI targets under 5 minutes for a pull request and skips Go jobs for Markdown-only changes, except under `docs/design/` and `docs/runbooks/`, which tests read.
- Integration tests and proofs share the local PostgreSQL with real release databases. Use test releases in 2099 from `internal/testpg` (never a real-looking release such as `20261109`), and drop a corpus database only through the marker-checked cleanup helper there; never `DROP DATABASE` by name alone.
- `make test-templates-prune` takes an exclusive test-run lock, refuses active tests and removes idle databases marked with 2099 test run keys and unused test builder roles; unmarked databases and builder templates are left in place. The one name-based drop is the existing `corpus_tpl_` rule, which removes every idle template except the current migration template. Run it only when no tests, no e2e run (setup through cleanup) and no manual session on a test database are in progress: an e2e fixture carries the same marker and holds no lock between its steps.
