# Batch response contract

Record the batch response gate on the MacBook workshop with
`corpus batch-contract record`, as specified in the
[batch contract record command](../design/batch-response-record.md). The gate
switches every OCR check and Anthropic classification run to batch response
format 2. It cannot be undone: the contract has no disable, and the gate row,
the store markers and the retained authorizations are never removed.

## Prepare

1. Use the workshop variables of [run a release](corpus-local.md#run-a-release)
   and the guard variables every guarded command needs: `CORPUS_OCR_STORE` and
   `CORPUS_SUBMISSIONS_DIR` as absolute, disjoint paths, the submissions root
   outside `CORPUS_CHECKPOINT_DIR` and `CORPUS_ARTIFACTS`, and an absolute
   `CORPUS_CHECKPOINT_DIR`.
2. Set `CORPUS_COSIGN` and `CORPUS_ORAS` as in
   [release inputs](release-inputs.md#tools).
3. Apply `corpus migrate`.
4. Remove every `corpus` binary older than the batch response guard and every
   worktree pinned to such a commit
   ([rollout step 2](../design/batch-response-guard.md#rollout-and-compatibility)).
   Those binaries take no invocation lock, so the record command cannot exclude
   them.
5. Choose the paths. Each must be absolute, reached without a symlink and owned
   by your account, so keep them under your home directory, never under `/tmp`
   or `/var`, which are symlinks on macOS:

```sh
TAG=vX.Y.Z
REPO=/absolute/path/to/trachuan
mkdir -p -m 700 "$HOME/trachuan-release-inputs" "$HOME/trachuan-record"
AUTH="$HOME/trachuan-release-inputs/image-$TAG"
BUILD_TREE="$(dirname "$REPO")/trachuan-worktrees/record-$TAG"
RECORD_BIN="$HOME/trachuan-record/corpus-$TAG"
```

`AUTH` must not exist yet; the fetch creates it.

## Enable

1. Fetch the enabling release, the signed image release whose
   `deploy/host/workshop-contracts.json` enables `batch_response_v2`
   ([fetch an image release](release-inputs.md#fetch-an-image-release)). It
   needs the network and refreshes the trust root that the record command then
   verifies against offline:

   ```sh
   corpus release-input fetch image "$TAG" --out "$AUTH"
   ```

2. Build the record binary in a clean worktree detached at the release's commit,
   with the binary outside the worktree:

   ```sh
   commit=$(/usr/bin/python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))["commit"])' "$AUTH/manifest.json")
   git -C "$REPO" cat-file -e "$commit^{commit}" || git -C "$REPO" fetch --tags origin
   git -C "$REPO" worktree add --detach "$BUILD_TREE" "$commit"
   (cd "$BUILD_TREE" && go build -buildvcs=true -o "$RECORD_BIN" ./apps/corpus/cmd/corpus)
   go version -m "$RECORD_BIN" | grep vcs
   ```

   `git fetch` runs only when the local repository lacks the commit, so it needs
   the network only then. The last line must show `vcs=git`,
   `vcs.revision=<commit>` and `vcs.modified=false`. A `go run` binary, a
   modified tree or another commit stops the record with
   `batch response binary_identity`.

3. Stop every `corpus ocr check` and every classification command
   (`corpus classify`, `corpus submissions`, `corpus cancel --submission`). The
   worker may keep running.
4. Run `corpus ocr check <cc> <rel> --scan` and settle every line it prints, as
   [scan before enabling](corpus-ocr.md#scan-before-enabling) describes, until
   it prints `result: clean`. Any `<cc> <rel>` works: the scan covers the whole
   workshop and needs no run row. Settle open batch submissions now, because
   under the gate a batch whose candidate fails the membership proof cannot be
   resolved.
5. Read before recording: once the command installs its first marker, every
   guarded command stops until the gate is recorded, and nothing removes the
   gate afterwards. A failure before that point leaves no marker.
6. Record:

   ```sh
   "$RECORD_BIN" batch-contract record --authorization "$AUTH"
   ```

   On first enabling the command runs the same scan under its own locks; when it
   finds anything it prints the scan's lines, then
   `batch response scan_unclean: ...`, writes nothing and exits 1. Settle the
   lines and run it again. Success prints one line for each item written, then
   the row:

   ```text
   published retained authorization
   published OCR store marker
   published submissions store marker
   batch response contract recorded: baseline <n>, release sequence <n>, commit <sha>, authorization <sha256>
   ```

7. Remove the build worktree: `git -C "$REPO" worktree remove "$BUILD_TREE"`.
   Keep `RECORD_BIN` and `AUTH` until the verification below passes.

## Verify

- Run the record command again: it prints only
  `batch response contract unchanged: ...` with the same values.
- `corpus ocr check <cc> <rel> --scan` prints `result: clean`.
- `ls -le "$CORPUS_OCR_STORE/batch-response-contract.json" "$CORPUS_SUBMISSIONS_DIR/batch-response-contract.json"`
  shows two regular files, mode `-rw-------`, owned by you, with no ACL entry.
- `~/Library/Application Support/trachuan/workshop-contracts/batch_response_v2/`
  holds a directory named by the authorization's SHA-256 with its three files.

From now on every OCR check writes the journaled format, and a binary older than
the guard stops at its first guarded write with `batch response writer_stale`.
Batch submissions are reconciled as in
[reconcile under the gate](corpus-ocr.md#reconcile-under-the-gate).

## Refusals

| Message                                   | Meaning and action                                                                                                                       |
| ----------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `authorization_unverified`                | The directory, signature, bundle hash or a retained copy does not verify. Fetch the release again; run `release-input trust-refresh`.    |
| `authorization_not_enabling`              | The release does not enable `batch_response_v2`. Use the enabling release or a later one.                                                |
| `authorization_order`                     | The descriptor's floors differ or are not below the release sequence. Do not record; report the release.                                 |
| `authorization_conflict`, `gate_conflict` | The authorization, a retained copy, the gate row or a marker name another baseline. Do not record; escalate.                             |
| `binary_identity`                         | The binary is not a clean build at the authorization's commit. Rebuild as above.                                                         |
| `guard_missing`                           | Migrations, the guard triggers, a setting default or the store roots are wrong. Fix them; the message names which.                       |
| `marker_invalid`                          | A marker is unsafe or malformed, or an entry with a staged marker's name is not a regular file. See [marker repair](#marker-repair).     |
| `workshop_busy`                           | Another guarded command, an OCR check or writers on the gate table hold a lock. Stop them and run again.                                 |
| `lock_lost`                               | The database session holding the record's lock ended before any marker was installed. Run again.                                         |
| `retention_failed`                        | The retained authorization directory or a copy fails its checks or differs. Fix ownership and modes; never delete or edit a copy.        |
| `scan_unclean`                            | First enabling found what would stop a format-2 run. Settle the printed lines.                                                           |
| `store markers exist without a gate: ...` | A marker exists and the gate does not. Every guarded command stops with `gate_missing` until the record command completes: run it again. |
| `... the gate could not be read: ...`     | The database was unreachable. When it is back, run the record command again; it prints `unchanged` if the gate was committed.            |

## Restore

After a workshop database restore, from a checkpoint as in
[restore from a checkpoint](corpus-local.md#restore-from-a-checkpoint) or after
losing the database, every guarded command stops with
`batch response gate_missing` while a marker exists. Before any other command:

1. Set `CORPUS_COSIGN` as in [prepare](#prepare) step 2 and run
   `corpus migrate`.
2. Pick the retained copy with the highest release sequence; every copy carries
   the same baseline, and the newest has the newest reviewed code:

   ```sh
   for d in "$HOME/Library/Application Support/trachuan/workshop-contracts/batch_response_v2"/*/; do
     /usr/bin/python3 -I -c 'import json,sys; m=json.load(open(sys.argv[1])); print(m["sequence"], m["release"], m["commit"], sys.argv[2])' "$d/manifest.json" "${d%/}"
   done | sort -n | tail -1
   ```

   Set `TAG` to the printed release, then `REPO`, `BUILD_TREE` and `RECORD_BIN`
   as in [prepare](#prepare) step 5, and `AUTH` to the printed directory instead
   of the fetch path. Build `RECORD_BIN` as in [enable](#enable) step 2. Offline
   this works when the local repository holds the commit, as it does on the
   account that recorded with that release; the Go module cache supplies the
   modules. Online, you may instead fetch the current production release into a
   new `AUTH` and build at its commit. If the account has no retained copy and
   no release can be fetched, stop: no other authorization exists.

3. Run `"$RECORD_BIN" batch-contract record --authorization "$AUTH"`. A restored
   dump that already holds the gate prints `unchanged`. With a marker present
   the command skips its scan.
4. Before any command that creates a run, run `corpus submissions --rebuild` to
   restore the classification ledger from the intent store
   ([batch submissions](../design/batch-submissions.md#response-captures)). If
   it stops with
   `save submission ledger: ERROR: insert or update on table "submission" violates foreign key constraint "submission_run_id_fkey"`,
   the intent store names a run that the restored dump lacks. The rebuild wrote
   nothing and classification admission stays blocked. Restore a newer
   checkpoint that holds that run and start again at step 1; if none holds it,
   escalate. If it stops with `intent <id> does not match run <id>`, the run's
   country or release differs from the retained intent. The rebuild wrote
   nothing and classification admission stays blocked. Restore a checkpoint with
   the matching run and start again at step 1; if none holds it, escalate with
   both ids. If it stops with `run <id> is newer than intent <id>`, restore a
   checkpoint holding the original run and start again at step 1. If the run is
   known to be original, the system clock may have stepped backwards; escalate.
   Never edit intents or timestamps. Timestamps establish ordering, not
   identity, and the check assumes the workshop and its database share one
   clock: with a remote database a refusal can be clock skew (escalate), and a
   pass does not prove the run is original, so the rule below is the only
   protection. If it stops with `run table busy; retry submission rebuild`, wait
   for the other run operation to finish and retry. Never start a run first: a
   new run could take the missing run's id.
5. Run `corpus ocr check <cc> <rel> --scan` and handle what a restore from
   before the gate can admit:
   - `submission <id> reason=no_replay_record`: a legacy open batch. Run
     `corpus ocr check <cc> <rel> --max-usd USD --reconcile` with the API key
     that created it, as in
     [reconcile under the gate](corpus-ocr.md#reconcile-under-the-gate).
   - `journal <id> reason=orphan_capture`, `unjournaled_version2_capture`,
     `call_mismatch` or `missing_capture`: the OCR store holds captures newer
     than the restored dump, because checkpoints hold the workshop dump and
     artifacts, not the OCR store. Restore the OCR store copy that matches the
     checkpoint if one exists; otherwise every OCR check stays stopped. Never
     delete captures; escalate with the listed ids.
   - A legacy batch older than the provider's 29-day result retention cannot
     prove its membership: `--reconcile` stops it for the operator. Collect the
     submission id and stop message and escalate.

6. Remove the build worktree: `git -C "$REPO" worktree remove "$BUILD_TREE"`.

## Marker repair

A guarded command stops with `batch response marker_missing` when the gate
exists and a store root lacks its marker. Set `CORPUS_COSIGN` as in
[prepare](#prepare) step 2, pick a retained copy, set the paths and build as in
[restore](#restore) step 2, run the record command with it, and remove the build
worktree with `git -C "$REPO" worktree remove "$BUILD_TREE"`. The command
publishes only the missing marker and prints `unchanged`.

`batch response marker_invalid` means a marker is unsafe or malformed. Check it
with `ls -le`: a marker must be a regular file with link count 1, owned by you,
mode `-rw-------`, with no ACL entry (`chmod -N <file>` removes one), holding
exactly `{"baseline_sequence":<n>,"contract":"batch_response_v2"}` and a
newline. Fix ownership, mode or ACL and run the command again. Never edit,
replace or remove a marker; a symlink, a directory, a second link or other bytes
needs escalation.

The record command removes stale staged marker files itself: regular files named
`.batch-response-contract-` and 16 lowercase hex characters. It refuses
`marker_invalid` only when an entry with such a name is not a regular file;
escalate that entry.
