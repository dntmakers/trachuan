# Restore and select a corpus release

On the [production host](host.md), after first start.

## Release a corpus

On the MacBook, with AWS CLI 2.34.0 or later, configure the profile
`trachuan-release-upload` with the OCI IAM user `trachuan-release-upload`
customer secret key. Run `aws configure --profile trachuan-release-upload`
yourself; the credential fields are `aws_access_key_id` and
`aws_secret_access_key`. Region is `ap-singapore-1`. The uploader uses that
named shared-credentials profile and supplies a temporary configuration with
path-style S3 addressing. It never reads or prints the keys. Set
`OCI_S3_ENDPOINT` to the releases bucket's HTTPS S3 compatibility endpoint.
Python 3.11 or later, `flock`, `curl`, `oras`, signed-in `gh` and `cosign`
v3.1.4 are also required. The uploader runs `cosign verify-blob` to verify the
production and previous releases' signed manifests. On macOS, install `flock`
with `brew install flock` if absent
([Homebrew](https://formulae.brew.sh/formula/flock)). The uploader prints its
AWS CLI version. The workflow installs and requires AWS CLI 2.40.0 and prints
its version.

### Install Cosign v3.1.4 for Apple silicon

Install the official `darwin-arm64` binary outside the checkout. Verify it with
the committed pin in `deploy/sigstore/cosign-checksums.json` before installing:

```sh
COSIGN_VERSION=v3.1.4
COSIGN_DIR="$HOME/.local/opt/cosign/$COSIGN_VERSION"
(
  set -eu
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  unset HTTPS_PROXY https_proxy HTTP_PROXY http_proxy
  curl -fsSL --retry 3 -o "$work/cosign" \
    "https://github.com/sigstore/cosign/releases/download/$COSIGN_VERSION/cosign-darwin-arm64"
  printf '%s  %s\n' \
    '9f9b8cd557cf2e5b3df3373a00baa005a86b02391e3e06dd0ce37b3a1533d3a4' \
    "$work/cosign" | shasum -a 256 --check --strict
  mkdir -p "$COSIGN_DIR"
  install -m 0755 "$work/cosign" "$COSIGN_DIR/cosign"
)
export PATH="$COSIGN_DIR:$PATH"
export CORPUS_COSIGN="$COSIGN_DIR/cosign"
command -v cosign
cosign version
```

The uploader uses `CORPUS_COSIGN`. The signing runner pins the ORAS v1.4.0 Linux
ARM64 archive. The host also checks the extracted Linux executable. On Apple
silicon, download `oras_1.4.0_darwin_arm64.tar.gz` and
`oras_1.4.0_checksums.txt` from the
[official release](https://github.com/oras-project/oras/releases/tag/v1.4.0)
into an empty private directory. Check the Darwin archive against its checksum
before extracting `oras`. Install it under the
[tool path rules](release-inputs.md#tools). Select the same binary for Go
through `CORPUS_ORAS` and Python through `PATH`.

```sh
export CORPUS_ORAS="$HOME/.local/opt/oras/v1.4.0/oras"
export PATH="${CORPUS_ORAS%/*}:$PATH"
test "$(command -v oras)" = "$CORPUS_ORAS" && oras version
```

A release compares with the production release from the moment its run is
created. Before the first `corpus start` with `--previous-report`, restart the
corpus worker on code that has the flag, so no older worker picks up the run.
Pass the uploaded `report.json` of the production release, exactly as its signed
`<cc>-production` manifest binds it. Never pass a stage evaluation artifact from
the artifact store. `corpus start` freezes that choice as the
[selected report](../design/release-evidence.md#selected-report) decision; a
different previous release needs a new run and `rel`.

If the workshop was rebuilt before this release, complete the
[predecessor checkpoint recovery](corpus-local.md#restore-from-a-checkpoint)
before creating the successor run.

Every `corpus start` that creates a run also takes `--classification-set SHA256`
or `--no-classification-set`. Update both the worker and the `corpus` binary
that runs `corpus start` before the first run created with these flags. To keep
the LLM subjects the production release serves, pass the set its run froze
(`classification_set_sha256` in the snapshot that
`corpus status <cc> <production rel>` prints), or run `corpus classify pack` and
pass a new digest. Review the `unassigned` gaps and the staged LLM gate before
upload. See [Publish](../design/classification-publish.md#rollout).

When the run is `evaluated`, accept reviewed legacy-policy gaps with
`corpus accept-gaps <cc> <rel> --kind <kind>`. Enforce-migrated
`knowledge_stale` rows instead require exact review decisions; do not
manufacture accepted timestamps. Follow the
[gap policy](../design/gap-finding-migration.md#named-migration-and-gate). The
report to upload is `report.json` of the run's `eval` artifact. A `corpus eval`
report cannot publish. The upload requires completed quality checks, passing
required gating comparisons in every product cohort with cases, and no research
override. All cohorts must be present; empty cohorts require no comparisons. An
`evaluated` run can have `quality_pass:false`; unavailable revision comparisons
fail quality and cannot pass upload or signing. A corrected report needs a new
run and `rel`, not a relabelled baseline.

Prepare a separate upload directory so the immutable build artifact stays
unchanged. Copy its dump, original manifest and build record without
regenerating the manifest. With `CORPUS_DATABASE_URL`,
`CORPUS_BUILDER_DATABASE_URL` and an absolute `CORPUS_ARTIFACTS` configured:

```sh
CC=vn
REL=20261120_1
REPOSITORY=$(gh repo view --json nameWithOwner --jq .nameWithOwner)
BUILD=/path/to/verified-build-artifact
UPLOAD=/path/to/new-upload-directory
PREVIOUS=/path/to/production-upload-directory/report.json
(
  set -eu
  production_rel=$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))["rel"])' "$PREVIOUS")
  status_json=$(corpus status "$CC" "$production_rel")
  set_sha=$(printf '%s' "$status_json" | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["Run"]["Snapshot"].get("classification_set_sha256", ""))')
  if [ -n "$set_sha" ]; then
    corpus start "$CC" "$REL" --previous-report "$PREVIOUS" --classification-set "$set_sha"
  else
    corpus start "$CC" "$REL" --previous-report "$PREVIOUS" --no-classification-set
  fi
)
```

After the run is `evaluated`:

```sh
artifact() {
  psql "$CORPUS_DATABASE_URL" -At -v cc="$CC" -v rel="$REL" -v stage="$1" <<'SQL'
SELECT a.path FROM run r
JOIN run_item i ON i.run_id = r.id
JOIN artifact a ON a.id = i.artifact_id
WHERE r.country = :'cc' AND r.rel = :'rel'
  AND i.stage = :'stage' AND i.state = 'done';
SQL
}
REPORT=$CORPUS_ARTIFACTS/$(artifact eval)/report.json
EVIDENCE=$CORPUS_ARTIFACTS/$(artifact evidence)
mkdir "$UPLOAD"
cp "$BUILD/corpus.dump" "$BUILD/MANIFEST.sha256" "$BUILD/build.json" "$UPLOAD/"
cp "$EVIDENCE/findings.json" "$EVIDENCE/identity.jsonl" "$EVIDENCE/changes.jsonl" "$UPLOAD/"
if python3 -I -c 'import json,sys; c=json.load(open(sys.argv[1])).get("gap_contract"); sys.exit(not(c and c["knowledge_report_sha256"] != "none"))' "$BUILD/build.json"; then
  cp "$BUILD/knowledge-report.json" "$UPLOAD/"
fi
corpus release-row "$CC" "$REL" --out "$UPLOAD/release.json"
bash scripts/corpus-upload.sh --dry-run --repository "$REPOSITORY" "$CC" "$REL" "$UPLOAD" "$REPORT"
bash scripts/corpus-upload.sh --repository "$REPOSITORY" "$CC" "$REL" "$UPLOAD" "$REPORT"
```

The older path is for `vn/20261118_2` only, whose run predates this rule: it has
no decision, so evaluate with
`corpus eval <cc> <rel> --out <directory> --previous <report.json>`, using the
production release's uploaded report, and upload that report. Its `release.json`
has no selected report hashes; upload refuses that shape for every other
release.

A release with a decision uploads its three
[evidence files](../design/release-evidence.md#upload) beside the dump. Opted-in
migration also copies the manifest-required knowledge report unchanged, as
above; never upload raw knowledge, run snapshots or the local eval gap
inventory. `corpus release-row` writes their SHA-256 into `release.json` from
the run's verified `evidence` artifact and refuses a decided run without one.
Upload and signing apply the [gate](../design/release-evidence.md#gate): they
refuse a missing file, a hash or binding that differs from the dump, build,
report or the previous release's signed manifest, a detector that is not
complete, and an `open` finding of a `blocking` or unlisted detector. They print
the count of `open` findings of `review` and `info` detectors, which do not
block.

The upload refuses unless production is settled: the report's previous `rel` and
SHA-256 must equal `rel` and `report.sha256` of the verified `<cc>-production`
manifest, and `release` of `https://trachuan.vn/api/v1/public/status` must be
that `rel`. A release still activating, waiting on recipes, failed or rolled
back by hand blocks it. Only `vn` can upload until that endpoint takes a
country. If production has moved on, the release needs a new run and `rel`.

Dry-run validates local files and prints the upload and dispatch plan without
calling AWS or GitHub. A real upload holds
`${HOME}/.cache/trachuan/corpus-upload.lock`, shared by all checkouts for the
same owner. The uploader creates the cache directory with mode `0700`, checks
the prefix is empty, uploads every object (`build.json` too from schema 8), then
rechecks every size and ETag against its upload receipt. It keeps the uploaded
report as `$UPLOAD/report.json` before dispatching `corpus-release.yml` from
`main` with the SHA-256 of the uploaded report and `release.json` as
`report_sha256` and `release_sha256`; signing refuses any other. Use that file
as `--previous-report` for the next release after this release becomes active.
If dispatch alone fails, do not upload again: run the uploader again with
`--dry-run` and the same arguments, whose last line is the dispatch command with
both hashes, and run that line. An older checkout dispatches without the hashes,
and the job refuses it; dispatch by hand the same way.

A partial upload reserves that prefix; use a new release id for a rebuilt
corpus. The signed manifest authorizes release; the report's `release_eligible`
remains false. Host activation follows
[corpus release](../design/corpus-release.md#host-activation).

First signing needs a nonempty `release_sha256`. Before signing or pushing, it
refuses a release whose `<cc>-<rel>` tag already exists and checks production
predecessor equality; a refusal leaves no tag or signature. A release without
selected report hashes is first-signed only at the cutoff `vn/20261118_2`; an
older release of that shape can only be signed again.

Signing a released `rel` again retries failed activation or requests a rollback.
It uses
[manifest-only re-signing](../design/corpus-release-recovery.md#re-sign-from-the-signed-manifest):
dispatch with that release's signed `report.sha256` and no `release_sha256`. The
job verifies the signed `<cc>-<rel>` manifest and copies every field except
`commit`, `sequence` and `heading_review`. It reads no bucket object, report or
fixture and holds no S3 key, so expired bucket objects do not block it.
`resign-check` verifies the manifest and prints the dispatch command; it takes
no upload directory:

```sh
python3 deploy/github/corpus_production.py resign-check vn <rel> --repository "$REPOSITORY"
```

Then run the printed `gh workflow run corpus-release.yml ...` line. A re-sign
that fails at "Require a signed release for an empty release pin" names a
release that was never signed, or a registry that could not be read anonymously
or verified (an `oras` or `cosign` error there); sign a new release first from
its upload, with its pins. A first sign that fails after the push follows
[first-sign recovery](release-first-sign-recovery.md).

When an earlier run pushed a release but failed to move `<cc>-production`, a
re-sign of it refuses unless its signed `previous` names production, as it does
after an interrupted first sign. Once another release holds production with a
higher sequence, the pushed release is no longer ahead: signing it again moves
the tag, the host refuses it because its `previous` is not the active release,
and uploads stay blocked. Recover by signing the active release again. A re-sign
refused as ahead of production follows
[re-sign recovery](release-resign-recovery.md).

### First release with a decision

Before uploading the first release whose `release.json` carries the decision
fields, confirm that production runs the updater release that accepts the
manifest's `evidence` field, and that the
[release floor](../design/release-floor.md) is at or above that image. An older
updater refuses the manifest before it binds the sequence; the same manifest
activates once the newer updater is installed.

### First release with reviewed knowledge

Before uploading the first release whose `sources/<cc>-knowledge.yaml` holds a
`provision_effect` or `relation` entry, confirm that production runs v0.1.19 or
later, which admits relation method `reviewed`, and that the
[release floor](../design/release-floor.md) is at or above that image, so no
rollback can reach an image that drops the warning.

Before uploading the first release whose build's `knowledge-report.json` records
an `applied` effect or relation, confirm that its selected `report.json` has a
passing
[`provision_effect` case](../design/evaluation-warning-cases.md#first-release)
with `outcome:"applied"`. A `redundant` outcome does not qualify.

### First release with migrated gap acceptance

Follow [migrated gap acceptance](corpus-gap-migration.md), including the
mandatory re-sign dependency and the fixed active observe release boundary
before enforce.

### Roll back a corpus release

Request a lasting rollback by signing the older release again, within its
retention window: run `resign-check` for it, as below, then the
`gh workflow run` line it prints, which carries that release's signed
`report.sha256`.

The new signature gives that release a new sequence, `<cc>-production` follows
it, and the host reactivates the retained database. A manual swap of
`corpus_release.active_db` leaves the tag behind, and the next upload refuses
until the two agree.

Check a rollback target ahead of need. The helper needs `oras` and `cosign`,
signs and pushes nothing, verifies the signed manifest and prints the dispatch
command:

```sh
python3 deploy/github/corpus_production.py resign-check vn <rel> --repository <owner/name>
```

The re-sign itself needs GHCR and Sigstore but no bucket object or S3 key.
Retained activation still needs compatible code and an intact OID/digest
binding; a fresh restore needs the dump. Signatures, pins, schemas and sequences
remain checked.

After an activation or rollback, [check the home sample](home-sample.md).
