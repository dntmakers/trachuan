# Ingress reopen: closing

How the updater closes public ingress and what each caller reports. It belongs
to [ingress reopen](ingress-reopen.md#closing), which owns who closes and
reopens ingress and how a run reports it.

- Closing has one order, in one function
  (`close_edges(host, interrupted_install)` in `deploy_ingress_edges.py`).
  `begin_close` clears the proof and `last_close`, counts the close and calls
  `record_first`, which reads the mode once and writes the intent record
  `opening` unless the deploy hold is present or the mode is `enabled`; then the
  hold closer runs, only when the mode is readable; then the stop closer. Its
  callers are `edges_closed`, `close_ingress`, `close_for_failure` (the
  stop-time close), `public_pending` (through `close_ingress`, and on an
  interrupt) and `Activator.secure_ingress`. The closers are `Host.hold` and
  `Host.cancel_edge`; `cancel_edge` clears the unverified-ingress flag only
  after the stop proof of `ensure_edges_closed`, and raises `EdgeStopUnproven`
  when the proof fails; an interrupted install uses
  `hold_for_interrupted_install` and `stop_edges_for_interrupted_install`, with
  their own proofs. During the closers the mode and the record result stay on
  the host (`host.recorded`), so `Host.hold` writes the record once per close;
  called on its own, `Host.hold` calls `record_first` itself, so the secrets
  phase and an activation write the record the same way. Every closer runs; the
  first real interrupt is re-raised after all of them ran. One walker
  (`caused_by` in `deploy_io.py`, behind `interrupt_of`, `interrupted` and
  `contract_failure`) follows both `__cause__` and `__context__`, so an error
  raised while an interrupt was being handled is that interrupt everywhere.
- With a `legacy` or absent projection, `edges_closed` reads the closure with
  its scope and runs `close_edges` for a public closure by an updater-broken
  reason (`unreadable`, `projection`), an `unsafe` record or an `opening` record
  without the hold, and sets the deploy hold whether or not Caddy still runs.
  The hold counts as present when `paths.hold.exists()` says so (`hold_present`;
  an error reading it counts as absent; a commit or a reopen needs a proven
  hold). Only the secrets phase due check, the stored `held` flag and the run
  report use `hold_maybe`, where an unreadable hold counts as present. No module
  but `deploy_ingress_edges.py` probes the hold directly (`ProductionProbeTest`
  flags `.hold.` followed by `exists`, `is_file`, `stat`, `lstat` and the like,
  and `os.path` or `os.stat` calls on it). The record goes first so that a
  crash, or a hold that fails, never strands Caddy down with nothing to find; a
  record written before a hold that then succeeds stays until the reopen
  discharges it. A set hold needs no record: a hold with a terminal or absent
  journal is always reopened by the recovery reopen. A connector-only closure
  (the operator hold, an unreadable connector state) never holds public Caddy.
- In `enabled` mode the deploy hold is owned admission's to clear. No closer
  writes a record. `edges_closed` sets no hold for an updater-broken reason: the
  edges still close by the closure invariant and the run fails at step `ingress`
  naming the reason. The secrets phase and an activation still set the deploy
  hold through `Host.hold`.
- When the mode cannot be read (an unreadable projection file), every closer
  writes the `opening` record if no hold exists, sets no hold, because the mode
  might be `enabled`, and stops the edges. `Host.hold` with an unreadable mode
  records and stops, sets no hold and no canonical fallback hold, and raises
  `ModeUnreadable` (`projection mode unreadable; edges stopped`). The next run
  with a readable mode removes the record in `enabled` or holds and reopens in
  `legacy`. An absent projection reads `absent`, not unknown.
- `Host.hold` collects the errors of the hold, the canonical fallback and the
  stop proof. With a readable mode it also stops the edges when the hold write
  fails, after the record. `close_edges` and `Host.hold` raise by one priority
  (`prioritized` in `deploy_ingress_edges.py`): an error that is not an
  `Exception`, then an interrupt anywhere in a chain, then `RecordUnwritable`
  (no hold and no read `opening` record), then the first ordinary error (the
  hold failure, then the stop error), then `ModeUnreadable`. `RecordUnwritable`
  and `ModeUnreadable` share the base `ClosingBlocked`.
- `edges_closed` reports a failed step at step `holds`, exit 1:
  `reopen record unwritable` (the record write failed and afterwards no hold is
  present and no `opening` record reads back; an `unsafe` record does not
  count), `deploy hold unavailable` (also when the hold marker write failed but
  the canonical fallback hold exists), `edge stop failed`, `edge stop unproven`,
  `reopen record unremovable` (`enabled` mode) and
  `projection mode unreadable; edges stopped`. It writes the closer's name, and
  the writer leads it as `ingress close failed: <outcome>` when the outcome has
  words, which is always so for `reopen record unwritable`. The name stays alone
  only when a hold was already on disk and the stop is proven, or when no close
  ran (`edge stop unproven` from the stop check, `reopen record unremovable`).
  The stop runs in every case, and an interrupt wins over each report. When its
  closers succeed for an updater-broken reason, it returns the reason, and the
  run reports it once as the ingress outcome at step `ingress` (`closed`, exit
  1). The other callers report through their own step. `close_ingress` raises an
  interrupt, or a `ClosingBlocked` (`reopen record unwritable`, then
  `caddy stop unproven` or `caddy stop failed` when Caddy is not proven stopped,
  then `projection mode unreadable; edges stopped`); other closer errors stay
  best effort there, so a hold that failed with the stop proven does not block.
  A pending public secret closes through `public_pending` and never reports an
  ordinary pending state while Caddy may still run: it raises, and the run fails
  at step `recovery`. A rotation inside the secrets phase or a corpus or
  frameworks `prepare` catches the `ClosingBlocked` in `Secrets.run`: the
  secrets result is `failed` with kind `withheld` and
  `ingress close failed: <reason>`, the phase returns not-proceed, and
  `Updater.secrets` writes `failed` at step `secrets` with the same message; the
  next run is due. A rotation's own `Host.hold` (from `_begin`) that cannot
  persist anything raises the same `ClosingBlocked` and, like every standalone
  `Host.hold`, leaves a `last_close` that describes it, so the text is the
  outcome,
  `ingress close failed: ingress hold failed; reopen record unwritable`, at step
  `secrets`; an activation's `Host.hold` failure at step `activate` is worded
  from that latest close like any other activation failure.
  `Activator.secure_ingress` raises the failure `prioritized` picks: an
  interrupt, then `RecordUnwritable`, then the first ordinary closer error, then
  `ModeUnreadable`. In `activate`, `recover` and `reconciled` an interrupt from
  securing replaces the error being handled; any other securing failure is only
  the state of the close, which the result words (below). The exceptions carry
  causes only: no code compares exception types to decide whether two close
  failures are the same, and none keeps an outcome string from an earlier close.
  `close_for_failure` makes the stop-time close and marks `host.announce`; the
  writer words it (the stop-request bullet below).
- Accepted residuals: Caddy can stay stopped with no reopen owed on disk in two
  cases. With a readable mode, the hold and both copies of the record
  ([the reopen record](ingress-reopen-record.md#the-intent-record)) fail to
  persist. With an unreadable mode, both copies fail to persist, since that
  closer sets no hold. The first run fails with
  `ingress close failed: ingress hold failed; reopen record unwritable` (or
  `projection mode unreadable; no hold set` in place of the hold part) at the
  step of the caller that closed: `holds`, `recovery` (a pending public secret),
  `secrets` or `activate`, with that step's own reason after it; later runs
  cannot know that a reopen is owed, and a run with a readable mode then reports
  success while Caddy stays down. The
  [deploy runbook](../runbooks/deploy-holds.md#reopen-record-unwritable) gives
  the operator's recovery.
- After a stop request the closers use only cancel-safe commands, and a stop
  request costs one close and one bounded stop command, so the 30 seconds the
  updater service has to stop (the
  [host budget](budgets-host.md#updater-stop-budget) reserves 10 of them for the
  helper container) hold. `Host.hold` skips its proof and raises
  `EdgeStopUnproven`, `cancel_edge` issues the single stop of both units and
  skips its proof too, `public_pending` skips its own close when its call
  already closed (`host.closes` counted one, which a start cannot undo),
  `reopen_ingress` closes through `close_edges`, and `Updater.failure` words the
  result from the close already done in the run (`close_for_failure`) instead of
  closing again. `Host.proven` is the only input for saying a stop is proven.
  `ensure_edges_closed` sets it when it proved both edges and clears it when it
  fails; every close starts by clearing it; the interrupted-install stop sets it
  on a pass and clears it on a failure; every start (`edge_started`: the host's
  Caddy and connector start, the election and bootstrap start, the reopen, the
  executor's start job) and every run start clear it. A Caddy start also clears
  `host.last_close`; a connector start (`edge_started(host, caddy=False)`)
  clears only the proof, because Caddy did not open and a later failure must
  still name the close. `record_first` never clears `last_close`: `close_edges`
  clears it when it starts, and a standalone `Host.hold`, which is a close too,
  leaves one that describes it (`note_hold_close`). There is one proof flag for
  both edges, so a connector start also clears the proof for Caddy: a later
  failure then words a held Caddy as `caddy stop unproven`, which understates
  and is safe. A stop that exits 0 is therefore never worded `caddy stopped`
  without a proof from after the last start, and `cancel_edge` proves unless
  `proven` is set. The closure check in `edges_closed` raises the interrupt at
  once when a stop request is pending, issuing no stop, and when its proof meets
  an interrupt it raises that interrupt, not an edge failure. The
  interrupted-install proof raises `EdgeStopUnproven` for every proof failure,
  so `caddy stop failed` means only that the stop command itself failed. An
  interrupt in any chained form (`InterruptedError`, `StopRequested`, a command
  error caused by one) propagates as that interrupt, never as an edge failure.
- Every text about a close comes from one function,
  `describe_close(host, closed, style)`, which words the state observed after
  the close: the hold file is present (`hold_present`), an `opening` record
  reads back, the stop is proven, the mode is unreadable, the record write
  failed. It never words an outcome from the type of an exception alone.
  - Hold part. File present: nothing, or `ingress hold set` when the hold closer
    raised (style `stop` only). File absent: `ingress hold failed` or
    `projection mode unreadable; no hold set`, then `reopen record kept` (an
    `opening` record reads back) or `reopen record unwritable` (the write failed
    and nothing reads back); in `enabled` mode neither.
  - Stop part. `caddy stopped` only when `Host.proven` is set. Otherwise
    `caddy stop failed` when the stop closer raised something other than a
    failed proof, else `caddy stop unproven`.
  - Style `stop` (the writer, when `host.announce` is set, appended to a failed
    run's reason) gives the hold part and the stop part, so a healthy close
    reads `; caddy stopped`, a close that set the hold but could not prove the
    stop reads `; ingress hold set; caddy stop unproven`, and the residual reads
    `; ingress hold failed; reopen record unwritable; caddy stopped`.
  - Style `cause` (`closing_lead`, `SecretsClosing.block`) names only what
    failed: the hold part when no hold file is present, the stop part unless it
    is `caddy stopped`; with a hold present and the stop proven it says nothing,
    so a later `cancel_edge` error adds no suffix. `Activator.secured` words
    nothing: it only returns an interrupt.
  - Style `reopen` (`failed()`): `deploy hold kept`,
    `edges stopped without a hold; reopen record kept`,
    `edges stopped without a hold or a reopen record` or
    `ingress may be open unverified`.
  - Where the text goes: the writer. `Result.write` (and `ReleaseResult.write`
    through `Result.led`) is the single home of the closing rule. Every result
    object the updater creates is bound to its `Host`; the writer computes the
    lead from host state at the moment it writes, for every status and every
    result file (`result.json`, `secrets.json`, `release.json`). Callers pass
    only their own reason; none calls `closing_lead` or builds
    `ingress close failed`, and a source test enforces both. The lead is
    `ingress close failed: <outcome>; <reason>` when
    `describe_close(host, host.last_close)` has words, the reason alone
    otherwise. The writer drops a part of the reason by provenance, not by text:
    the text of a closing failure is marked where it is raised
    (`ClosingBlocked.__str__` and the closer constants return `Closer`, and
    `reasons` carries the marks through every join and through `ReasonError`,
    which the release result of a `prepare` uses). A marked part is dropped when
    the outcome has words, because the outcome says it, including the stop texts
    of `Closed.stopping()`; with no words it stays, so a close that was the only
    failure still names its closer. `reasons` joins whole parts, as passed (an
    argument, or a part of an earlier joined reason with its mark), in
    first-seen order, and never splits or compares the semicolon-separated
    pieces inside a part: a part repeated by text collapses to one copy, and
    when a plain part and a marked part have the same text the one copy is
    unmarked, so the writer keeps it. Two parts that share a tail both stay
    whole. After a Caddy start `host.last_close` is cleared and there is no
    closing text; a connector start clears only the proof. A stop-time or
    contract failure marks `host.announce`, which switches the outcome to the
    `stop` style: a healthy close appends `; caddy stopped` to the reason. A
    contract failure whose host cannot be built binds the result to
    `UnreachableHost`, whose outcome is `ingress hold failed`. A rewrite
    (`refresh`, `report_ingress`) recomputes the lead from the raw reason, so it
    never doubles.
  - The cause is the first non-closing reason of the run (the activation,
    rollback or secrets reason). A rollback whose reopen the gate refused
    records that refusal in the run's reopen outcome. In an activation
    (`Updater.failure`) the result reads `ingress stays closed: <reason>` for
    every reason, owner-held or updater state. At run start (step `recovery`)
    the recovery message comes first: an updater-state reason appends
    `; ingress stays closed: <reason>`, and an owner-held reason is only a
    warning at step `ingress`. `ingress reopened by the rollback` needs the
    positive fact that the rollback opened Caddy. When a later failure closes
    again after a rollback opened Caddy (`Activator.secured`), `opened` is reset
    and the reopen outcome is the gate's refusal when it has one, idle
    otherwise: the updater's own re-close is never reported as an owner hold,
    and the writer words it from `host.last_close`. A closing-only failure
    followed by a stopped recovery names the closer when the close left no
    outcome to word.
  - Exit status. After the phases, `report_ingress` checks the same state: a run
    whose `host.last_close` still has words (Caddy closed, no later start)
    exits 1. `failed`, `stopped` and `rolled_back` are exempt from a status
    change and keep it; `ok`, `verified`, `current` and `skipped` become
    `failed` at step `ingress`, keeping the led message (`bootstrap` never calls
    `report_ingress`, so `bootstrapped` is not converted). A `stopped` or
    `rolled_back` result written by a failure path already exits 1. One written
    by `noop` (the manifest was already seen and the journal is stopped or
    rolled back) leaves the exit status unchanged by this check: `stopped` exits
    1 in production, because the `corpus` and `frameworks` phases return False
    while the journal is stopped; `rolled_back` exits 0 when this process made
    no close that left something wrong, so there is nothing to lead. A close
    that leaves something wrong raises before `noop` runs, and any other path to
    it still exits 1 through the same check. An oversized rewrite publishes the
    overflow receipt and still exits 1. `waiting` exists only in `release.json`,
    which never sets the exit status: its status stays, the message is led, and
    the main result owns the failure.
  - `edges_closed` writes the closer's name and the writer turns it into
    `ingress close failed: <outcome>` when the outcome has words.
    `Closed.failure()` is the one place that raises a close failure: it wraps a
    raw closer error in a `ClosingBlocked` named after the closer, through
    `closer_failure`, and `Activator.apply` wraps its own raw `Host.hold` and
    Caddy stop errors the same way, so no result reads
    `command failed or run interrupted` with nothing about ingress. Every close
    starts through `begin_close` (the standalone `Host.hold` too): it clears
    `proven` and `last_close`, counts the close and reads the mode, and a
    standalone hold leaves a `last_close` that describes it (`note_hold_close`).
    `Secrets` blocked closes keep the closer's text and the original reason in
    `phase.blocked` (`<name>: <code>`, with the partition prefix); the writer
    drops the closer's text when the outcome has words and keeps both otherwise,
    and leads it in `secrets.json`, in `result.json` and in the release result
    of a corpus or frameworks `prepare`. A `Host.hold` failure in a rotation or
    an activation is worded from the close it leaves, like any other.
  - A rollback that fails ends `stopped` with `reason_of` of the real error as
    the recovery message: a `ValueError`'s text, a command error's reason and
    detail, and `command failed or run interrupted` for any other error.
- The secrets phase never stops Caddy without a deploy hold, except when the
  mode cannot be read, where `Host.hold` records, stops and fails (above).
  `Secrets.recreate` sets the hold itself before it stops Caddy, and the public
  rotation sets it before it replaces a secret.
- A rotation needs a positive classification before it begins: a classification
  error withholds it, on the public path and on the portal path, and nothing
  closes. A rotation that reaches public units then asks `gate_refusal`
  ([the gate check](ingress-reopen.md#the-gate-check)) whether the restart would
  be refused. If so it is withheld: no secret is replaced, Caddy keeps running,
  no pending record is written, and a pending record that exists stays with its
  hold. A private portal rotation is not gated. The refusal is reported by owner
  (see [Reporting](ingress-reopen.md#reporting)).
- The operator hold closes only the portal and connector, never public Caddy
  (the gate checks the deploy and restore holds). To keep Caddy closed, use the
  deploy hold with the timer and its service stopped
  ([deploy runbook](../runbooks/deploy.md#keep-caddy-closed)).

## When a result cannot be written

A write of `result.json` or the log that fails raises `ResultUnwritable`
carrying that write's own result. Every write call tries once and raises a fresh
error, and a later write that can succeed lands; no code retries a failed write,
so a run makes one attempt per write call, whichever `Result` objects share
`deploy.log`. The log line comes before the previous-result warning, so the last
failed write is always a result. `main` exits 1 and prints
`result not written: <reason>: <path>` (or `log not written`,
`result written but not synced`, `log written but not synced` when the data
landed and only the sync failed), then the last result the run tried to write,
with its closing lead, because that lead cannot reach the disk. `failure()`
records that line as `failed` at the step of the lost record with the cause once
and `intended <status>: <message>`, so a lost `ok` reads
`intended ok: release activated`; stderr and `result.json` say the same when it
can be written. A configuration failure whose result cannot be written prints
both lines, then the configuration message; a pure write failure never carries
the configuration message. Only a failed `result not written` keeps the old
`result.json`, so the watch keeps reading the previous status until
[deploy result stale](host-watch.md#signals) fires after an hour. The reason is
the operating system's, for any `OSError`: a missing state directory reads
`No such file or directory`.
