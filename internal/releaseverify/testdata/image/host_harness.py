import json
from pathlib import Path
import subprocess
import sys
import tempfile

root, release, trust_path, cosign = map(Path, sys.argv[1:])
sys.path[:0] = [str(root / 'deploy/host')]
from updater import deploy_verify
from updater.deploy_verify import policy

original_run = subprocess.run
calls = []


def run_cosign(args, **kwargs):
    calls.append(args[1])
    command = ['/usr/bin/sandbox-exec', '-p', '(version 1)(allow default)(deny network*)',
               str(cosign), args[1], '--trusted-root', str(trust_path), *args[2:]]
    with tempfile.TemporaryDirectory() as home:
        return original_run(command, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                            env={'HOME': home, 'TMPDIR': home, 'PATH': '/usr/bin:/bin'}, timeout=60)


result = {'accepted': False, 'sha256': '', 'descriptor': False}
try:
    digest, manifest = deploy_verify.verify_manifest(release, policy(root / 'deploy/host/deploy-policy.json'), run_cosign)
    files = deploy_verify.bundle(release / 'host-bundle.tar.gz', manifest)
    result = {'accepted': True, 'sha256': digest, 'descriptor': 'workshop-contracts.json' in files}
except (ValueError, subprocess.CalledProcessError):
    pass
result['calls'] = len(calls)
print(json.dumps(result))
