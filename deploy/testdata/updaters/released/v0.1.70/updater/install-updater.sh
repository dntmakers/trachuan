#!/usr/bin/env bash
set -euo pipefail
lock_fd=${TRACHUAN_DEPLOY_LOCK_FD:-}
[[ $lock_fd =~ ^[1-9][0-9]*$ && $lock_fd -gt 2 ]] || { echo 'install-updater: requires the inherited deploy lock' >&2; exit 1; }
unlocked() {
 "$@" {lock_fd}<&-
}
staged=
pointer=
cleanup() {
 [[ -z $staged ]] || rm -rf "$staged" || true
 [[ -z $pointer ]] || rm -rf "$pointer" || true
}
finish() {
 local status=$?
 unlocked cleanup
 exit "$status"
}
trap 'finish' EXIT
source_file() {
 [[ -f $1 && ! -L $1 ]]
}
file_entry() {
 [[ ! -L $1 && ( ! -e $1 || -f $1 ) ]]
}
directory_entry() {
 [[ ! -L $1 && ( ! -e $1 || -d $1 ) ]]
}
verify_tree() {
 python3 -I - "$1" "$2" <<'PY'
import hashlib
import os
from pathlib import Path
import re
import stat
import sys


def refuse(reason):
    sys.exit('install-updater: ' + reason)


root, version = Path(sys.argv[1]), sys.argv[2]
try:
    for directory in (root.parent, root, root / 'fixtures'):
        info = directory.lstat()
        if not stat.S_ISDIR(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o755:
            refuse('unsafe updater tree directory')
    names = sorted(os.listdir(root))
    modules = sorted(name for name in names if re.fullmatch(r'deploy_[^/]*\.py', name))
    files = ['__init__.py', *modules, 'main.py', 'proof.py', 'publish.py', 'fixtures/proof-manifest.json']
    if os.listdir(root.parent) != ['updater'] or names != sorted([*files[:-1], 'fixtures']) or \
            os.listdir(root / 'fixtures') != ['proof-manifest.json']:
        refuse('updater tree is not the closed support set')
    lines = ''
    for name in files:
        info = (root / name).lstat()
        if not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o644:
            refuse('unsafe updater tree file')
        lines += '%s  %s\n' % (hashlib.sha256((root / name).read_bytes()).hexdigest(), name)
except OSError as error:
    refuse('unreadable updater tree: %s' % error.strerror)
if hashlib.sha256(lines.encode()).hexdigest() != version:
    refuse('updater tree digest does not match its version')
PY
}
check_inputs() {
 [[ $# == 2 && $1 != *[[:cntrl:]]* && $2 != *[[:cntrl:]]* && $2 == /* && $2 != */ && $2 != *//* && $2 != */./* && $2 != */. && $2 != */../* && $2 != */.. ]]
 target=$2
 IFS=/ read -r -a parts <<<"${target#/}"
 prefix=
 for part in "${parts[@]}"; do
  prefix=$prefix/$part
  directory_entry "$prefix"
 done
 directory_entry "$target/updaters"
 [[ ! -e $target/updater || -L $target/updater ]]
 source_dir=$(cd "$1" && pwd)
 bundle=$(dirname "$source_dir")
 [[ -d $source_dir/fixtures && ! -L $source_dir/fixtures ]]
 for file in "$source_dir"/deploy_*.py "$source_dir"/{__init__.py,main.py,proof.py,publish.py,trachuan-deploy,proof.sh} \
  "$source_dir/fixtures/proof-manifest.json" "$bundle/ingress-hold.py"; do
  source_file "$file"
 done
 provision=(provision-admin-portal.sh provision-admin-portal.sql admin-portal-pg_hba.conf)
 runtime=(provision-auth-runtime.sh provision-auth-runtime.sql auth-runtime-grants.sql)
 for file in ingress-hold.py trachuan-deploy proof.sh "${provision[@]}" "${runtime[@]}"; do
  file_entry "$target/$file"
 done
 count=0
 runtime_count=0
 for file in "${provision[@]}"; do
  if [[ -e $bundle/$file || -L $bundle/$file ]]; then
   source_file "$bundle/$file"
   count=$((count + 1))
  fi
 done
 for file in "${runtime[@]}"; do
  if [[ -e $bundle/$file || -L $bundle/$file ]]; then
   source_file "$bundle/$file"
   runtime_count=$((runtime_count + 1))
  fi
 done
 [[ $count == 3 || ( $count == 0 && ! -e $target/provision-admin-portal.sh ) ]]
 [[ $runtime_count == 3 || ( $runtime_count == 0 && ! -e $target/provision-auth-runtime.sh ) ]]
 export LC_ALL=C
 version=$(cd "$source_dir" && sha256sum __init__.py deploy_*.py main.py proof.py publish.py fixtures/proof-manifest.json | sha256sum | cut -d' ' -f1)
 destination=$target/updaters/$version
 [[ ! -L $destination ]]
 [[ ! -e $destination ]] || verify_tree "$destination/updater" "$version"
}
publish_updater() {
 install -d -m 0755 "$target" "$target/updaters"
 for stale in "$target"/updaters/.staging.* "$target"/.updater-link.*; do
  [[ ! -e $stale && ! -L $stale ]] || rm -rf "$stale"
 done
 if [[ ! -e $destination ]]; then
  staged=$(mktemp -d "$target/updaters/.staging.XXXXXX")
  chmod 0755 "$staged"
  install -d -m 0755 "$staged/updater" "$staged/updater/fixtures"
  for module in "$source_dir"/deploy_*.py "$source_dir"/{__init__.py,main.py,proof.py,publish.py}; do
   install -m 0644 "$module" "$staged/updater/${module##*/}"
  done
  install -m 0644 "$source_dir/fixtures/proof-manifest.json" "$staged/updater/fixtures/proof-manifest.json"
  python3 -I "$source_dir/publish.py" tree "$staged"
  mv "$staged" "$destination"
  python3 -I "$source_dir/publish.py" directory "$target/updaters"
 fi
 verify_tree "$destination/updater" "$version"
 python3 -I "$source_dir/publish.py" executable "$bundle/ingress-hold.py" "$target/ingress-hold.py"
 if [[ $count == 3 ]]; then
  for file in "${provision[@]}"; do
   kind='file'
   [[ $file != *.sh ]] || kind=executable
   python3 -I "$source_dir/publish.py" "$kind" "$bundle/$file" "$target/$file"
  done
 fi
 if [[ $runtime_count == 3 ]]; then
  for file in "${runtime[@]}"; do
   kind='file'
   [[ $file != *.sh ]] || kind=executable
   python3 -I "$source_dir/publish.py" "$kind" "$bundle/$file" "$target/$file"
  done
 fi
 pointer=$(mktemp -d "$target/.updater-link.XXXXXX")
 ln -s "$destination/updater" "$pointer/updater"
 python3 -I "$source_dir/publish.py" rename "$pointer/updater" "$target/updater"
 rmdir "$pointer"
 for script in trachuan-deploy proof.sh; do
  python3 -I "$source_dir/publish.py" executable "$source_dir/$script" "$target/$script"
 done
}
retire_updaters() {
 touch "$destination"
 python3 -I - "$target/updaters" <<'PY'
from pathlib import Path
import re
import shutil
import sys
versions = [path for path in Path(sys.argv[1]).iterdir()
            if re.fullmatch('[0-9a-f]{64}', path.name) and path.is_dir() and not path.is_symlink()]
for path in sorted(versions, key=lambda path: path.stat().st_mtime_ns, reverse=True)[5:]:
    shutil.rmtree(path)
PY
}
unlocked check_inputs "$@"
python3 -I "$source_dir/publish.py" ingress-withdraw
unlocked publish_updater
"$target/trachuan-deploy" ingress-support --policy "$bundle/deploy-policy.json"
"$target/trachuan-deploy" elect-ingress --installer
unlocked retire_updaters
