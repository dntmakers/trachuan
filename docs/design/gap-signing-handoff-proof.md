# Offline proof of the corpus signing handoff

The
[publication contract](gap-predecessor-publication.md#immutable-signing-and-registry-handoff)
requires the pinned Linux Cosign sign/verify pair and ORAS to consume the same
sealed bytes. This synthetic proof checks that binary/descriptor behavior only.
It does not prove production OIDC, certificate identity, transparency or K/V
policy. Keep production certificate checks and signing configuration unchanged;
the local key and no-log flags below are for this isolated proof only.

| Tool, Linux arm64    | Verified download SHA-256                                          |
| -------------------- | ------------------------------------------------------------------ |
| Cosign v3.1.4 binary | `ade83b7aac62e131cacfe96d958948b2150cc9efec46a570a2649b8e27dedad2` |
| ORAS v1.3.6 tar.gz   | `b84269e78dfc2d5329a4aab373da3200de95e6c138338cf6c66c10c0a3f248c1` |

Stage these tools in separate new private directories using the URLs in
[`install-tools.sh`](../../deploy/github/install-tools.sh). Copy the Python
block below to `proof.py` in a separate trusted directory and create an empty
private work directory. Run on Linux arm64 with standard-library Python in the
cached image; no image pull, credentials, project files or external endpoint is
needed. The container's network is disabled. Keys and local OCI layout are
synthetic and removed by `TemporaryDirectory` on exit.

```sh
podman run --pull=never --network=none --rm \
  -v "${PROOF_COSIGN_DIR:?}:/probe-cosign:ro" \
  -v "${PROOF_ORAS_DIR:?}:/probe-tool:ro" \
  -v "${PROOF_CODE_DIR:?}:/probe-code:ro" \
  -v "${PROOF_WORK_DIR:?}:/probe-work:rw" \
  -w / docker.io/library/golang:1.27 python3 -I /probe-code/proof.py
```

```python
import base64
import fcntl
import hashlib
import json
import os
import platform
from pathlib import Path
import resource
import subprocess
import tempfile

LIMIT = 2 * 1024 * 1024
SEALS = fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW | fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL

def limit_output():
    resource.setrlimit(resource.RLIMIT_FSIZE, (LIMIT, LIMIT))

def require_sealed(descriptor):
    assert fcntl.fcntl(descriptor, fcntl.F_GET_SEALS) & SEALS == SEALS

def seal(descriptor):
    fcntl.fcntl(descriptor, fcntl.F_ADD_SEALS, SEALS)
    require_sealed(descriptor)

with tempfile.TemporaryDirectory(dir='/probe-work', prefix='cosign-handoff-') as temporary:
    root = Path(temporary)
    env = {'PATH': '/usr/bin:/bin', 'HOME': str(root), 'COSIGN_PASSWORD': ''}
    cosign = '/probe-cosign/cosign'
    fds = []
    def run(args, descriptors=(), sized=False, success=True):
        result = subprocess.run(args, cwd=root, env=env, pass_fds=descriptors, preexec_fn=limit_output if sized else None, capture_output=True, text=True, timeout=30)
        if success and result.returncode:
            print(json.dumps({'failed_command': args[1], 'exit': result.returncode, 'error': result.stderr.replace(str(root), '<probe>')[-2500:]}))
            raise SystemExit(result.returncode)
        return result
    try:
        run([cosign, 'generate-key-pair', '--output-key-prefix', str(root / 'key')])
        config = root / 'offline.json'
        run([cosign, 'signing-config', 'create', '--no-default-fulcio', '--no-default-oidc', '--no-default-rekor', '--no-default-tsa', '--out', str(config)])
        manifest = b'{"synthetic":true}'
        manifest_fd = os.memfd_create('manifest', os.MFD_CLOEXEC | os.MFD_ALLOW_SEALING)
        fds.append(manifest_fd)
        bundle_fd = os.memfd_create('bundle', os.MFD_CLOEXEC | os.MFD_ALLOW_SEALING)
        fds.append(bundle_fd)
        try:
            require_sealed(bundle_fd)
        except AssertionError:
            unsealed_rejected = True
        else:
            raise AssertionError('unsealed bundle admitted')
        os.write(manifest_fd, manifest)
        seal(manifest_fd)
        assert os.pread(manifest_fd, len(manifest) + 1, 0) == manifest
        mpath, bpath = f'/proc/self/fd/{manifest_fd}', f'/proc/self/fd/{bundle_fd}'
        run([cosign, 'sign-blob', '--yes', '--key', str(root / 'key.key'), '--signing-config', str(config), '--bundle', bpath, mpath], tuple(fds), sized=True)
        size = os.fstat(bundle_fd).st_size
        assert 0 < size <= LIMIT
        seal(bundle_fd)
        bundle = os.pread(bundle_fd, size + 1, 0)
        decoded = json.loads(bundle)
        assert not decoded.get('verificationMaterial', {}).get('tlogEntries')
        signed_hash = decoded['messageSignature']['messageDigest']
        assert signed_hash['algorithm'] == 'SHA2_256'
        assert base64.b64decode(signed_hash['digest'], validate=True) == hashlib.sha256(manifest).digest()
        run([cosign, 'verify-blob', '--key', str(root / 'key.pub'), '--insecure-ignore-tlog=true', '--bundle', bpath, mpath], tuple(fds))
        assert os.pread(bundle_fd, size + 1, 0) == bundle
        altered = root / 'altered.json'
        altered.write_bytes(b'{"synthetic":false}')
        negative = run([cosign, 'verify-blob', '--key', str(root / 'key.pub'), '--insecure-ignore-tlog=true', '--bundle', bpath, str(altered)], (bundle_fd,), success=False)
        assert negative.returncode != 0
        blocked = 0
        for descriptor in fds:
            for operation in [lambda fd=descriptor: os.pwrite(fd, b'x', 0), lambda fd=descriptor: os.ftruncate(fd, 0), lambda fd=descriptor: os.ftruncate(fd, os.fstat(fd).st_size + 1)]:
                try:
                    operation()
                except PermissionError:
                    blocked += 1
                else:
                    raise AssertionError('sealed content changed')
        stage = root / 'stage'
        stage.mkdir(mode=0o700)
        for name, descriptor in [('manifest.json', manifest_fd), ('manifest.sigstore.json', bundle_fd)]:
            (stage / name).symlink_to(f'/proc/self/fd/{descriptor}')
        pushed = subprocess.run(['/probe-tool/oras', 'push', '--oci-layout', str(root / 'layout') + ':v1', '--artifact-type', 'application/vnd.example.synthetic.v1', 'manifest.json:application/json', 'manifest.sigstore.json:application/vnd.dev.sigstore.bundle.v0.3+json'], cwd=stage, env=env, pass_fds=tuple(fds), capture_output=True, text=True, timeout=30)
        assert pushed.returncode == 0, pushed.stderr[-1000:]
        index = json.loads((root / 'layout/index.json').read_bytes())
        digest = index['manifests'][0]['digest'].split(':')[1]
        obj = json.loads((root / 'layout/blobs/sha256' / digest).read_bytes())
        expected = {'manifest.json': manifest, 'manifest.sigstore.json': bundle}
        actual = {layer['annotations']['org.opencontainers.image.title']: layer['digest'] for layer in obj['layers']}
        assert actual == {name: 'sha256:' + hashlib.sha256(data).hexdigest() for name, data in expected.items()}
        for name, digest in actual.items():
            assert (root / 'layout/blobs/sha256' / digest.split(':')[1]).read_bytes() == expected[name]
        capped = os.memfd_create('size-limit', os.MFD_CLOEXEC | os.MFD_ALLOW_SEALING)
        fds.append(capped)
        cap_result = run(['/usr/bin/python3', '-I', '-c', 'import os,sys; fd=int(sys.argv[1]); os.write(fd, b"x" * (3 * 1024 * 1024)); os.write(fd, b"x")', str(capped)], (capped,), sized=True, success=False)
        assert cap_result.returncode != 0 and os.fstat(capped).st_size <= LIMIT
        print(json.dumps({'architecture': platform.machine(), 'cosign': '3.1.4', 'oras': '1.3.6', 'manifest_sha256': hashlib.sha256(manifest).hexdigest(), 'bundle_sha256': hashlib.sha256(bundle).hexdigest(), 'sign_verify_same_sealed_manifest': True, 'bundle_sealed_before_verify': True, 'unsealed_bundle_rejected': unsealed_rejected, 'tlog_entries': 0, 'altered_manifest_rejected': True, 'sealed_mutations_blocked': blocked, 'bundle_output_size_limit_enforced': True, 'oci_layout_layer_bytes_and_digests_match': True}))
    finally:
        for descriptor in fds:
            os.close(descriptor)
```

Success requires sealed sign/verify input, bundle sealing before verification,
unsealed-bundle and altered-manifest rejection, six blocked write/grow/shrink
attempts, output-cap failure, zero log entries and exact local OCI layer
bytes/names/digests. The manifest SHA-256 is
`a8198524f58e72b56283ab71ebddada22840f108b46ef7165bb3fca9919c5558`; the bundle
hash varies with each temporary key/signature, so the proof prints and compares
its actual hash rather than a fixed expected value. This performs no real OIDC
flow, public transparency-log entry, remote registry push or production signing.
Production identity verification and actual publisher K/V wiring remain separate
enablement checks in the publication contract.
