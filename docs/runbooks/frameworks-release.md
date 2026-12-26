# Release a frameworks corpus

How a control frameworks release goes from the MacBook to the
[production host](host.md). The design is
[frameworks release](../design/frameworks-release.md); this runbook gives the
commands. Licensed material stays in the places of
[access](../design/frameworks-access.md#licensed-material-and-where-it-may-be):
nothing below may print, paste or upload framework text, and the measured index
size and server memory of a real release are private evidence.

## Before the first release

The order is [frameworks release](../design/frameworks-release.md#order). Check
each step before the next:

1. **Owner.** `server_frameworks_key` exists in Vault, generated as
   [Key and flag](../design/frameworks-release.md#key-and-flag) says, and
   OpenTofu is applied (`deploy/oci`: the `trachuan-frameworks-releases` bucket,
   the `trachuan-frameworks-verify` user and group, the upload, verify and host
   statements). The verify user's customer secret key is stored in the GitHub
   environment `frameworks-release` as `FRAMEWORKS_READ_KEY_ID` and
   `FRAMEWORKS_READ_KEY_SECRET`, with the variable `OCI_S3_ENDPOINT`.
2. **Image A** is live: its policy lists `server_frameworks_key` and its updater
   has reconciled it. On the host, as `trachuan`:

   ```sh
   sudo -iu trachuan
   export XDG_RUNTIME_DIR=/run/user/$(id -u)
   podman secret ls --format '{{.Name}}' | grep -x server_frameworks_key
   ```

   No output means image A's updater has not created it yet. Each updater run
   reconciles secrets before it checks the mounts of a new image, so image B
   activates once the secret exists; if it is still absent after that
   reconciliation, activation fails at step `secrets` with
   `secret missing: server_frameworks_key` and the serving image stays. Do not
   tag image B until this prints the name.

3. **Image B** is live: `deploy/host/deploy-policy.json` has the `frameworks`
   block, the server Quadlet mounts the key and `server.env` sets
   `SERVER_FRAMEWORKS=false`. The phase waits with reason `release floor` until
   the stored release floor reaches the block's `min_release_floor`. Before a
   release is published, the result reads `current` with "no frameworks release
   published":

   ```sh
   sudo cat /srv/trachuan/state/deploy/release-frameworks.json
   sudo tail -n 20 /var/log/trachuan/release-frameworks.log
   ```

4. **The reader image and its floor.** The serving image reads frameworks schema
   2, typed mapping edges and the downstream files, and the release floor in
   force is at or above that image's sequence, so no rollback reaches an image
   that cannot read the release. v0.1.64 (Images run 79) is the first such
   image. Do not upload or sign before the host metric `deploy_release_floor`
   (namespace `trachuan_host`) reads at least 79.

## Build on the MacBook

`corpus frameworks build <rel>` runs every step in order, offline; the contract
is [frameworks build](../design/frameworks-build.md). It reads the licensed
files from `FRAMEWORKS_SOURCE_DIR` (the owner's clone of `compliary-private`)
and writes under `FRAMEWORKS_WORK_DIR/<rel>/`. Both must be absolute and outside
every synced folder; the command refuses iCloud Drive, Dropbox, Google Drive,
OneDrive, `~/Desktop` and `~/Documents`.

Before building, check that the image the host runs can read what this release
needs. A release with an agent-corrected OCR reading needs the readers for
snapshot 4, parse 7, frameworks schema 2 and every parser the registry names.
Compare the serving tag with the commit that added the newest of them:

```sh
git merge-base --is-ancestor "$READER_COMMIT" "$SERVING_TAG" && echo supported
```

If the serving image is older, tag and deploy a new image before building the
release. A release published to an older image does not activate: the host keeps
it `waiting` on a schema, recipe or query hash reason, or the smoke test fails
when only a parser binding is missing ([activation](#activation-on-the-host)).

```sh
set -a; . ./.env; set +a
export FRAMEWORKS_SOURCE_DIR=/absolute/path/to/compliary-private
export FRAMEWORKS_WORK_DIR=/absolute/path/outside/sync/frameworks-work
export CORPUS_BUILDER_DATABASE_URL="postgres://corpus_builder:${BUILDER_PASSWORD}@127.0.0.1:25433/postgres"
export CORPUS_PG_DUMP=/opt/homebrew/opt/postgresql@18/bin/pg_dump
export CORPUS_PG_RESTORE=/opt/homebrew/opt/postgresql@18/bin/pg_restore
REL=20261123
corpus frameworks build "$REL"
corpus frameworks release-row "$REL"
```

The builder URL and the shell follow the
[local corpus](corpus-local.md#run-a-release) connection rules.

The `embed` step calls the document embedder at `CORPUS_EMBEDDER_URL` (default
`http://127.0.0.1:8092`) and `evaluate` the Go query embedder at
`CORPUS_QUERY_EMBEDDER_URL` (default `http://127.0.0.1:8091`,
[embedding services](embedding-services.md)); start both first.

A rerun skips every step directory that still validates and stops at the first
that does not, naming it; remove that directory and every later one, or start a
new `rel`. A failed step leaves only a `.tmp-*` directory, removed by the next
run. There is no gap acceptance: a blocking gap (`ocr_blocked`, `title_missing`
on a `licensed` version) makes `quality_pass` false, and the uploader refuses
the release.

## Upload and sign

The uploader takes `FRAMEWORKS_WORK_DIR/<rel>/` and needs the AWS CLI profile,
`OCI_S3_ENDPOINT`, `flock`, `oras`, signed-in `gh` and cosign v3.1.4, as for law
([release a corpus](release-restore.md#release-a-corpus)), plus `pg_restore` 18
(`CORPUS_PG_RESTORE`, set above) to check the dump's schema. It shares the law
uploader's lock and never overwrites a prefix.

```sh
REPOSITORY=dntmakers/trachuan
bash scripts/corpus-upload.sh --dry-run --repository "$REPOSITORY" frameworks "$REL"
bash scripts/corpus-upload.sh --repository "$REPOSITORY" frameworks "$REL"
```

Dry-run validates the files and prints the upload and dispatch plan; its last
line is the dispatch command. The real run uploads the seven objects to
`frameworks/<rel>/` in `trachuan-frameworks-releases`, rechecks every size, and
dispatches `frameworks-release.yml` from `main` with the SHA-256 of the report
it validated. The first release names no previous report; every later one must
name the active `frameworks-production` release's report. If only the dispatch
failed, do not upload again: run the dry-run with the same arguments and run its
last line.

The workflow signs the manifest and pushes it to
`ghcr.io/dntmakers/trachuan-corpus-release` as `frameworks-<rel>` and moves
`frameworks-production`. Its job holds nothing after it ends.

## Activation on the host

The updater's `frameworks` phase runs after the law phase, under the same locks,
and activates the release as the law phase does: restore into
`frameworks_<rel>`, checks, smoke, pointer swap
([host activation](../design/frameworks-release.md#host)). The first release is
accepted only with no `frameworks_release` row (bootstrap); after that, a new
release must name the active one as `previous`. Watch the same two files as in
step 3 and the `release_failed` and `release_waiting_age_seconds` metrics with
`kind` `frameworks` ([alarms](alarms.md)). A law activation never writes the
frameworks pointer, and the reverse.

`waiting` with a schema, recipe or query hash reason means the serving image
does not support this release; a newer image or a release built for this one
clears it.

## Measure memory with both corpora active

The flag stays off until this measurement fits
[host budgets](../design/budgets-host.md#host-memory-estimates). It needs the
host, so the coordinator runs it. Check that at least 3 GB is free first
(`free -m`): the probe runs beside the serving server.

The probe is a one-off server from the serving image with the flag on and the
server Quadlet's limits (no swap, no core dumps, four CPUs, 2,500 MB). It holds
no token and serves no one: it listens on a loopback port that Caddy does not
route, with a loopback public URL and no SMTP host, so it starts with mail
disabled and never claims a mail row. The frameworks release opens on its own at
start; the law release loads on the first resolve, which the token-free
`/readyz` call triggers. The server logs each load (`sparse postings` with
`status`, `frameworks release` with `status`).

On the host, as `trachuan`:

```sh
sudo -iu trachuan
export XDG_RUNTIME_DIR=/run/user/$(id -u)
PORT=18080
SERVER_IMAGE=$(grep '^SERVER_IMAGE=' /srv/trachuan/host/images.env | cut -d= -f2-)
CID=$(podman run -d --timeout 900 --network host \
  --user 65532:65532 --cap-drop=ALL --security-opt=no-new-privileges --read-only \
  --cpus=4 --memory=2500m --memory-swap=2500m --memory-reservation=2000m \
  --ulimit core=0 --env-file /srv/trachuan/host/server.env \
  -e SERVER_LISTEN="127.0.0.1:$PORT" -e SERVER_PUBLIC_URL="http://127.0.0.1:$PORT" \
  -e SERVER_SMTP_HOST= -e SERVER_FRAMEWORKS=true \
  --secret google_client_secret,type=env,target=GOOGLE_CLIENT_SECRET \
  --secret server_auth_database_url,type=env,target=SERVER_AUTH_DATABASE_URL \
  --secret server_corpus_database_url,type=env,target=SERVER_CORPUS_DATABASE_URL \
  --secret account_keys,type=mount,target=/run/secrets/account_keys,uid=65532,gid=65532,mode=0400 \
  --secret server_frameworks_key,type=mount,target=/run/secrets/server_frameworks_key,uid=65532,gid=65532,mode=0400 \
  "$SERVER_IMAGE" serve) || exit 1
trap 'podman rm -f "$CID" >/dev/null 2>&1' EXIT
```

`--memory-swap` equal to `--memory` gives the probe no swap, as
`MemorySwapMax=0` does for the service, and `--timeout` ends it after 15 minutes
even if the shell dies. Every later command uses the returned container ID,
never a name. Set `LAW_REL` to `release` of
`https://trachuan.vn/api/v1/public/status` and `FW_REL` to the active frameworks
`rel` from `release-frameworks.json`. Within a five-minute deadline, call
`/readyz` (each call bounded to 5 seconds) until it answers 200, then require in
the probe's own log `mail_disabled`, `ready` postings for `LAW_REL` and an
`opened` frameworks release for `FW_REL`; anything else ends the probe as
failed. The log parser is the host's `python3`:

```sh
LAW_REL='...'
FW_REL='...'
status() {
  podman logs "$CID" 2>&1 | python3 -c '
import json, sys
msg, rel, out = sys.argv[1], sys.argv[2], ""
for line in sys.stdin:
    try:
        record = json.loads(line)
    except ValueError:
        continue
    if isinstance(record, dict) and record.get("msg") == msg and (not rel or record.get("release") == rel):
        out = record.get("status") or msg
print(out)' "$1" "$2"
}
end=$((SECONDS + 300))
ready=
while [ "$SECONDS" -lt "$end" ]; do
  code=$(curl -q -s --max-time 5 --noproxy '*' -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/readyz")
  mail=$(status mail_disabled '')
  law=$(status 'sparse postings' "$LAW_REL")
  fw=$(status 'frameworks release' "$FW_REL")
  if [ "$code" = 200 ] && [ -n "$mail" ] && [ "$law" = ready ] && [ "$fw" = opened ]; then ready=1; break; fi
  if [ -n "$fw" ] && [ "$fw" != opened ]; then break; fi
  sleep 5
done
echo "readyz=${code:-none} mail=${mail:-enabled} law=${law:-none} frameworks=${fw:-none}"
[ -n "$ready" ] || exit 1
```

Then record the probe's resident memory; the EXIT trap removes it:

```sh
PID=$(podman inspect --format '{{.State.Pid}}' "$CID")
grep -E '^(VmRSS|VmHWM)' "/proc/$PID/status"
exit
```

Compare `VmHWM` with the server row and its 2,500 MB container limit. Write the
figures only to private evidence under `FRAMEWORKS_WORK_DIR` and give them to
the coordinator; they are derived from licensed files and never enter Git, a
pull request or a log. Search caches fill only with traffic and are already
bounded by their byte caps in the budget.

## Entitlement and flag

**Owner decision.** The owner's entitlement is the only one until the licence
terms review. On the host, as `trachuan`, set `OWNER_EMAIL` to the owner's
account email:

```sh
OWNER_EMAIL='...'
podman exec trachuan-server /app/server admin frameworks allow \
  --email "$OWNER_EMAIL" --scope '*' --by owner --note 'owner entitlement'
podman exec trachuan-server /app/server admin frameworks list
```

`revoke` takes the same `--email`, `--scope` and `--by`. Turning the flag on is
an image change (`SERVER_FRAMEWORKS=entitled` in `deploy/host/server.env`), made
after the memory check. Acceptance then runs with an entitled and a non-entitled
account: the entitled one reads every version, and the non-entitled one sees
what the flag off shows (no framework tools, 404 on `/api/v1/frameworks`).
`SERVER_FRAMEWORKS=true`, which shows reduced records to every account, waits
for the licence terms review
([rollout](../design/frameworks-access.md#rollout)).

## Retry and roll back

Dispatching `frameworks-release.yml` again for the same `rel`, with
`report.sha256` from its signed `frameworks-<rel>` manifest, signs a new
sequence and retries a failed activation. Dispatching it for an older retained
`rel` with that release's signed report hash is a rollback; the host reactivates
the retained database. Set `REL` to the release and `REPORT_SHA256` to
`report.sha256` of its signed manifest:

```sh
REL='...'
REPORT_SHA256='...'
gh workflow run frameworks-release.yml --repo dntmakers/trachuan --ref main \
  -f rel="$REL" -f report_sha256="$REPORT_SHA256"
```

The uploader compares a new release's previous report with the signed
`frameworks-production` manifest, not with the host's pointer. A manual swap of
`frameworks_release.active_db` leaves the two apart: an upload can then pass and
wait at activation, because its `previous` is not the active release. Before the
next upload, the coordinator confirms that the host's active frameworks release
and `frameworks-production` name the same `rel`.
