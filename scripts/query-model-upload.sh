#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 5 || $2 != --recipe || $4 != --out ]]; then
  printf '%s\n' 'usage: query-model-upload.sh <bundle-dir> --recipe <describe.json> --out <descriptor.json>' >&2
  exit 2
fi

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
umask 077
directory=$(mktemp -d)
trap 'rm -rf "$directory"' EXIT
export PYTHONDONTWRITEBYTECODE=1
export AWS_CONFIG_FILE="$directory/config"
export AWS_REQUEST_CHECKSUM_CALCULATION=when_required
printf '%s\n' '[profile trachuan-release-upload]' 'region = ap-singapore-1' \
  's3 =' '    addressing_style = path' '    signature_version = s3v4' > "$AWS_CONFIG_FILE"
python3 "$root/deploy/github/query_model_upload.py" "$@"
