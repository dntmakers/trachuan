# Prepare a signed law release input

Fetch and verify a signed law release on the MacBook for the law review check
and the framework build, as specified in
[signed release inputs](../design/signed-release-inputs.md). The command writes
a new directory holding exactly `manifest.json`, `manifest.sigstore.json` and
`corpus.dump`, all verified, and never changes an existing directory.

## Tools

Install each tool at a path that is a regular file, reached without symlinks,
owned by your account or root, with every parent directory owned by your account
or root and not writable by group or others. Homebrew paths fail this check (the
Cellar is group-writable and `bin/` holds symlinks).

| Variable        | Tool                                                    | Check before each run                             |
| --------------- | ------------------------------------------------------- | ------------------------------------------------- |
| `CORPUS_COSIGN` | Cosign v3.1.4 release binary for the platform           | SHA-256 against the pin embedded in `corpus`      |
| `CORPUS_ORAS`   | ORAS v1.3.6 release binary                              | version 1.3.6                                     |
| `CORPUS_AWS`    | AWS CLI v2, official package installed for your account | major version 2; only needed without a local dump |

Download Cosign and ORAS from their GitHub releases and check the binary or
archive against the release checksum file; that file's `linux-arm64` line must
equal the pin in `deploy/github/install-tools.sh`. For the AWS CLI, check the
package with `pkgutil --check-signature AWSCLIV2.pkg` (Amazon Developer ID,
notarized), then install it for your account with
`installer -pkg AWSCLIV2.pkg -target CurrentUserHomeDirectory -applyChoiceChangesXML <choices>`,
where the choices file sets a custom location such as `~/.local/opt`.

## Fetch

```sh
export CORPUS_COSIGN=/absolute/path/cosign CORPUS_ORAS=/absolute/path/oras
corpus release-input fetch vn <rel> --out <new-dir> --local-dump <upload-dir>/corpus.dump
```

With the retained upload copy, `--local-dump` avoids a download. Without it,
also set `CORPUS_AWS`; the command derives the Object Storage endpoint from the
namespace and region in the embedded policy (an `OCI_S3_ENDPOINT` that differs
is refused) and uses the `trachuan-release-upload` profile with a private
temporary AWS configuration (path-style addressing, SigV4), removed before
publishing.

The command refreshes the Sigstore trust root through Cosign's TUF with the
mirror pinned, so it needs network access. Later commands that read the
directory verify offline against that root. `--out` must not exist, and its
parent must pass the same ownership checks as the tools.

Exit 3 means the directory was published but could neither be made durable nor
withdrawn. The command removes it when it can; when the message says cleanup is
incomplete, remove `--out` by hand before fetching again and never read it.
