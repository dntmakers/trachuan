# Local OCR commands

These commands run on the MacBook with the workshop database and artifact
variables from [local corpus operations](corpus-local.md#run-a-release).

## Fresh OCR

Install trusted Poppler tools as described in
[run a release](corpus-local.md#run-a-release). Set `CORPUS_OCR_STORE`,
`GOOGLE_APPLICATION_CREDENTIALS` (an ADC credentials file outside the
repository) and `GOOGLE_CLOUD_PROJECT` (the billing project). Use the workshop
database and artifact variables above. Credentials come only from the named
readable regular file. Vision and token requests ignore proxy variables and
refuse redirects. Token acquisition stops on cancellation or after 30 seconds.

```sh
corpus ocr vision <cc> <rel> --max-pages 100 --dry-run
corpus ocr vision <cc> <rel> --max-pages 100 --limit-docs 5
```

Dry run counts verified PDFs without rendering or credentials. The live command
sends one grayscale JPEG page at 200 dpi and quality 90 per request to Google
Cloud Vision, with language hint `vi`. Only PDFs in verified fetch bundles of
the run are sent. The request limit includes retries. Rendering uses at most 256
MB of scratch space; each page is at most 7 MB. At most eight page requests run
at once; joined text is at most 50 MB. Use `--pdf SHA256` for a comparison
beside imported text. Fresh text still needs `corpus ocr check` before extract
can use it; imported text keeps priority when both entries exist.

## OCR cross-check pass

Start the version 3 pass with ten documents:

```sh
(
  set +a
  . "$HOME/.config/claude-api-keys.env" || exit
  ANTHROPIC_API_KEY="$ANTHROPIC_API_KEY_DANNY2" corpus ocr check vn 20990101 \
    --model claude-opus-5-5 --effort high --check-version 3 \
    --limit-docs 10 --max-usd 10
)
```

The key file is outside the repository; its variables are set only inside the
subshell, never exported in the session and never printed.

Use the intended run's country and release. Version 3 sends JPEG pages at 200
dpi with eight documents in flight by default. Use `--in-flight N` (1 to 8) to
set the limit for version 3 or 4. Review the cost and verdict lines before
continuing with a higher cumulative `--max-usd` under the same checker id.
`--dry-run` renders and counts tokens but sends no generation request and writes
nothing. Versions 3 and 4 refuse `--batch`. If the owner chooses the 150 dpi
fallback, use `--check-version 4` for the entire pass; each version keeps its
own results and cumulative spend.

```sh
corpus ocr review vn 20990101 --model claude-opus-5-5 --effort high \
  --check-version 3
```

## OCR check guard

`corpus ocr check` in every mode, `--dry-run` included, opens the batch response
guard as the [classification commands](corpus-local.md#classification-commands)
do. It needs `corpus migrate` applied, absolute disjoint `CORPUS_OCR_STORE` and
`CORPUS_SUBMISSIONS_DIR`, and an absolute `CORPUS_CHECKPOINT_DIR`; otherwise it
stops with
`batch response guard_missing: CORPUS_SUBMISSIONS_DIR must be an absolute path`
or another `batch response guard_missing` reason. A
`batch-response-contract.json` marker in either store root without the gate
stops it with `batch response gate_missing`: the gate must be restored
([restore](corpus-batch-contract.md#restore)). With the gate,
`batch response marker_missing` means a store root lacks its marker and
`batch response marker_invalid` that a marker is unsafe or malformed; both are
repaired as in [marker repair](corpus-batch-contract.md#marker-repair).
`corpus ocr vision` and `corpus ocr review` write no guarded table and need none
of this.

Every mode except `--dry-run` holds the shared invocation lock for its whole run
and stops at once with `batch response workshop_busy` while another process
holds that lock exclusively. `--dry-run` takes no invocation lock, calls only
the free token counting endpoint and writes nothing.

Each attempt write runs in its own guarded transaction, and each provider call
first proves the lock session is alive. `batch response lock_lost` means that
session ended: the command stops before its next write and keeps every
reservation; only the one call in flight can have reached the provider. A
`preparing` attempt left behind becomes `uncertain` after ten minutes and blocks
new work until `--reconcile` or `--abandon`, as for any interrupted batch.
`batch response gate_changed` means the gate was recorded during the run; start
the command again.

With an empty gate, every mode also stops with
`batch response gate_missing: the OCR batch journal holds version-2 records`
when any OCR batch journal row exists, and with
`batch response gate_missing: OCR capture <id> carries a format version` when a
capture file carries a `format_version` field. No store holds either before the
gate is recorded; never delete evidence to pass this check. Any other capture
problem is listed on stderr and the run continues as before:
`OCR capture <id> needs repair before enabling: <reason>`, with reason
`unreadable`, `malformed`, `not_private` or `not_regular`, and
`OCR capture directory needs repair before enabling: not_private` or
`unreadable`. Repair each listed file before the gate is recorded, because a run
under the gate stops on it.

After the gate is recorded, every mode holds `check.lock`, so a dry run needs a
root that a writing run has initialized, and writing modes hold one
workshop-wide OCR lock instead of the per-checker lock, so only one writing OCR
check runs per workshop at a time. Losing that lock stops the run with
`batch response lock_lost`. A writing run first replays retained Create and Get
captures and only then builds the provider client, so recovery needs no API key.
Under the gate an operator can meet these refusals:

- `OCR batch submission <id> has no replay record and blocks new work; use --reconcile`:
  a batch submitted before the gate; no new work runs until it is reconciled.
- `OCR submission <id> has a captured 2xx or oversized Create or a binding candidate; use --reconcile, never --abandon`:
  the provider may hold that batch, so `--abandon` is refused.
- `OCR batch submission <id>: this key's batch listing does not show batch <id> in the submission's creation window; reconcile with the key that created it, or the batch was created outside the window`:
  nothing was written. Run `--reconcile` again with the key that created the
  submission; if that key also stops here, the batch was created more than ten
  minutes after the submission's first attempt and needs operator
  reconciliation.
- `the provider batch listing exceeds 50 pages of 1000 batches; operator reconciliation required`,
  `the provider batch listing is not newest first; operator reconciliation required`
  or
  `provider batch <id> results exceed the discovery bound; operator reconciliation required`:
  discovery would read more than its bound, or the provider returned its listing
  out of order; nothing was written.
- `OCR batch submission <id> has competing candidates; operator reconciliation required`
  or
  `provider batch <id> carries part of submission <id>; operator reconciliation required`:
  `--reconcile` found more than one possible batch, or a batch that holds only
  some of the submission's requests; nothing was attached.
- `OCR batch Create for submission <id> established no receipt (<reason>); its reservations stay until --reconcile`:
  the Create response proved no batch; its attempts stay reserved.
- `OCR batch <id> belongs to another submission; operator reconciliation required`:
  two submissions name one provider batch; nothing was attached.
- `OCR batch submission <id> belongs to another provider account`: run with the
  key the submission was created with.

Only `corpus batch-contract record` records the gate
([batch response contract](corpus-batch-contract.md)); until it runs, every run
takes the empty-gate path above.

## Reconcile under the gate

Under the gate, `corpus ocr check <cc> <rel> --max-usd USD --reconcile` binds
each batch submission of the checker whose attempts are `uncertain`, or
`submitted` without a receipt, to its provider batch without creating another
batch. It takes the batch from the submission's persisted candidate, its
attempts' recorded batch id or the batch named in a successful Create response;
with none, it lists the provider's ended batches created around the submission
and takes the one whose results carry exactly the submission's requests. It then
reads that batch once through the journal and attaches it after the results
prove the membership. A batch still running leaves the submission pending: run
`--reconcile` again after it ends. Reconcile a submission, a legacy one
included, with the API key that created it: another key's listing does not show
the batch, so the run stops and writes nothing, and a submission already
recorded with another key's account is refused. One stopped submission does not
stop the others; the command lists every stop at the end.

A submission whose persisted candidate fails the membership proof stays stopped:
the journal never replaces a candidate, its reservation stays held, `--abandon`
is refused, and while it is uncertain that checker's new work is blocked. The
proof fails when the batch holds other requests, or when the provider no longer
returns the results, after its 29-day retention. Collect the submission id, the
candidate batch id, the provider console's view of that batch and the stop
message, and escalate; no command resolves this state yet.

## Scan before enabling

Before the gate is recorded, run

```sh
\1 The scan is workshop-wide: it reads both stores and every
submission and does not depend on the release, so any well-formed country and
release work, with or without a run. A malformed country or release exits 2. It stops with `another OCR check command holds this store`
while a writing check runs, scans a store that never had a writer without
creating anything, writes nothing and sends no provider request. Each line names
a subject and a reason code, never captured content, field names or paths:

- `capture <id> reason=<code>` with `not_regular`, `unreadable`, `not_private`,
  `too_large` or `invalid`;
- `capture_directory reason=<code>` with `not_private`, `unreadable` or
  `unrecognized_entry`;
- `journal <id> reason=<code>` for a discovery rule the full scan refuses:
  `orphan_capture`, `shared_batch`, `cursor_mismatch`,
  `unjournaled_version2_capture`, `call_mismatch`, `membership_mismatch`,
  `interrupted_call_file`, `digest_mismatch`, `missing_capture`,
  `mixed_version`, `unrecognized_entry` or `scan_refused`, with the id it names
  when it names one;
- `journal reason=version2_evidence_without_gate` when, with no gate, a journal
  row or a capture carrying a format version exists, which stops every run with
  `gate_missing`;
- `submission <id> reason=no_replay_record` for an open batch submission that a
  format-2 run would block on until `--reconcile`.

The last line is `result: clean` with exit status 0, or
`result: would stop a format-2 run` with exit status 1. Repair or settle every
listed item, collecting in-flight batches with ordinary runs first, and run the
scan again until it is clean. The scan is a point-in-time report: on first
enabling the record command runs the same scan again under its own locks and
stops with `batch response scan_unclean` on any finding
([enable](corpus-batch-contract.md#enable)).
```
