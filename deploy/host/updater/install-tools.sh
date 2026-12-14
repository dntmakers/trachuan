#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $(uname -s) == Linux && $(uname -m) == aarch64 ]]
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
target=$1
[[ ! -L $target ]]
cosign_sha=ade83b7aac62e131cacfe96d958948b2150cc9efec46a570a2649b8e27dedad2
oras_sha=17ecd52b18b3ebd3afb07e24229c3fd8b8ca0110f9c460878750a42e45f4241e
archive_sha=0791fc200831563e498638d30e8ee8aac20ad1da2610760120fe3f770e12a8a4
matches() {
 [[ -f $1 && ! -L $1 ]] && printf '%s  %s\n' "$2" "$1" | sha256sum --check --strict >/dev/null 2>&1
}
need_cosign=true
need_oras=true
if [[ -x $target/cosign ]] && matches "$target/cosign" "$cosign_sha"; then need_cosign=false; fi
if [[ -x $target/oras ]] && matches "$target/oras" "$oras_sha"; then need_oras=false; fi
if [[ $need_cosign == false && $need_oras == false ]]; then exit 0; fi
install -d -m 0755 "$target"
target=$(cd "$target" && pwd)
directory=$(mktemp -d)
trap 'rm -rf "$directory"' EXIT
cd "$directory"
if [[ $need_cosign == true ]]; then
 curl -fsSL --retry 3 -o cosign https://github.com/sigstore/cosign/releases/download/v3.1.4/cosign-linux-arm64
 matches cosign "$cosign_sha"
 python3 -I "$here/publish.py" executable cosign "$target/cosign"
fi
if [[ $need_oras == true ]]; then
 curl -fsSL --retry 3 -o oras.tar.gz https://github.com/oras-project/oras/releases/download/v1.4.0/oras_1.4.0_linux_arm64.tar.gz
 matches oras.tar.gz "$archive_sha"
 tar -xzf oras.tar.gz oras
 matches oras "$oras_sha"
 python3 -I "$here/publish.py" executable oras "$target/oras"
fi
