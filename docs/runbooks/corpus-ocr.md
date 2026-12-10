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
stops it with `batch response gate_missing`. `corpus ocr vision` and
`corpus ocr review` write no guarded table and need none of this.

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
- `OCR submission <id> has a captured 2xx or oversized Create; use --reconcile, never --abandon`:
  the provider may hold that batch, so `--abandon` is refused.
- `--reconcile under batch response format 2 needs candidate binding, which this corpus binary does not run`:
  reconciliation under the gate needs a later `corpus` build; the refused run
  changed nothing.
- `OCR batch Create for submission <id> established no receipt (<reason>); its reservations stay until --reconcile`:
  the Create response proved no batch; its attempts stay reserved.
- `OCR batch <id> belongs to another submission; operator reconciliation required`:
  two submissions name one provider batch; nothing was attached.
- `OCR batch submission <id> belongs to another provider account`: run with the
  key the submission was created with.
