import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
from unittest.mock import patch

root, manifest_path, bundle_path, trust_path, cosign = map(Path, sys.argv[1:])
sys.path[:0] = [str(root / 'deploy/github'), str(root / 'deploy/host')]
from updater import deploy_corpus_verify
from updater.deploy_verify import policy
import signing

original_run = subprocess.run
result = {}
with tempfile.TemporaryDirectory() as directory:
    path = Path(directory)
    data = manifest_path.read_bytes()
    path.joinpath('manifest.json').write_bytes(data)
    path.joinpath('manifest.sigstore.json').write_bytes(bundle_path.read_bytes())
    environment = {'HOME': directory, 'TMPDIR': directory, 'PATH': '/usr/bin:/bin'}
    calls = {'host': 0, 'signing': 0}
    active = None

    def run_cosign(args, **kwargs):
        calls[active] += 1
        command = ['/usr/bin/sandbox-exec', '-p', '(version 1)(allow default)(deny network*)',
                   str(cosign), args[1], '--trusted-root', str(trust_path), *args[2:]]
        return original_run(command, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                            env=environment, timeout=30)

    active = 'host'
    try:
        digest, _ = deploy_corpus_verify.verify(path, policy(root / 'deploy/host/deploy-policy.json'), run_cosign)
        result['host'] = {'accepted': True, 'sha256': digest}
    except (ValueError, subprocess.CalledProcessError):
        result['host'] = {'accepted': False, 'sha256': ''}

    active = 'signing'
    try:
        with patch('signing.subprocess.run', side_effect=run_cosign):
            signing.verify(path / 'manifest.json', path / 'manifest.sigstore.json', 'dntmakers/trachuan',
                           'corpus-release.yml', 'refs/heads/main', 'b' * 40)
        result['signing'] = {'accepted': True, 'sha256': hashlib.sha256(data).hexdigest()}
    except (ValueError, subprocess.CalledProcessError):
        result['signing'] = {'accepted': False, 'sha256': ''}
    result['calls'] = calls
print(json.dumps(result))
