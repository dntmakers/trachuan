#!/usr/bin/env bash
set -euo pipefail
# shellcheck source=SCRIPTDIR/install-steps.sh disable=SC1091
source "$(dirname "${BASH_SOURCE[0]}")/install-steps.sh"
cd /
fail() { echo "install-closed: $*" >&2; exit 1; }
refuse() { echo "install-closed: $*" >&2; exit 65; }
[[ $(id -u) == 0 ]] || fail 'run as root from the updater'
[[ ${TRACHUAN_DEPLOY_LOCK_FD+x} ]] || fail 'requires the inherited deploy lock'
acquire_deploy_lock || fail 'cannot acquire deploy lock'
{
 [[ $# == 1 ]] || fail 'usage: install-closed.sh bundle-directory'
 bundle=$(realpath "$1")
 [[ -d $bundle/quadlet && -f $bundle/images.env ]] || refuse 'incomplete host bundle'
 check_host_bundle
 install_host_files
 for config in images.env server.env web.env; do
  replace_host_file "$bundle/$config" "/srv/trachuan/host/$config" root 0644
 done
 install_host_templates
 render_host_units
} {deploy_lock_fd}<&-
