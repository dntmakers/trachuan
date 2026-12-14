#!/usr/bin/env bash
set -euo pipefail
[[ $(uname -s) == Linux && $(uname -m) == aarch64 ]]
directory=$(mktemp -d)
trap 'rm -rf "$directory"' EXIT
cd "$directory"
curl -fsSL --retry 3 -o cosign https://github.com/sigstore/cosign/releases/download/v3.1.4/cosign-linux-arm64
printf '%s\n' 'ade83b7aac62e131cacfe96d958948b2150cc9efec46a570a2649b8e27dedad2  cosign' | sha256sum --check --strict
curl -fsSL --retry 3 -o oras.tar.gz https://github.com/oras-project/oras/releases/download/v1.4.0/oras_1.4.0_linux_arm64.tar.gz
printf '%s\n' '0791fc200831563e498638d30e8ee8aac20ad1da2610760120fe3f770e12a8a4  oras.tar.gz' | sha256sum --check --strict
tar -xzf oras.tar.gz oras
install -d "$RUNNER_TEMP/release-bin"
install -m 0755 cosign oras "$RUNNER_TEMP/release-bin/"
printf '%s\n' "$RUNNER_TEMP/release-bin" >> "$GITHUB_PATH"
