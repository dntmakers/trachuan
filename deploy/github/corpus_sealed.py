import base64
from dataclasses import dataclass
import errno
import fcntl
import hashlib
import os
from pathlib import Path
import resource
import selectors
import stat
import subprocess
import sys
import tempfile
import time

from manifest import require_match
from repositories import require_listed
from signing import bundle_shape, strict_json

MANIFEST_LIMIT = 1024 * 1024
BUNDLE_LIMIT = 2 * 1024 * 1024
REPORT_LIMIT = 16 * 1024 * 1024
RELEASE_LIMIT = 16 * 1024 * 1024
FINDINGS_LIMIT = 16 * 1024 * 1024
OUTPUT_LIMIT = 256 * 1024
COMMAND_TIMEOUT = 300
CORPUS_ARTIFACT_TYPE = 'application/vnd.trachuan.corpus-release.v1'
MANIFEST_MEDIA_TYPE = 'application/json'
BUNDLE_MEDIA_TYPE = 'application/vnd.dev.sigstore.bundle.v0.3+json'
OIDC_ISSUER = 'https://token.actions.githubusercontent.com'
_SEAL_ATTRS = ('F_ADD_SEALS', 'F_GET_SEALS', 'F_SEAL_WRITE', 'F_SEAL_GROW', 'F_SEAL_SHRINK', 'F_SEAL_SEAL')


@dataclass(frozen=True)
class PublishedArtifact:
    artifact_digest: str
    manifest_sha256: str
    bundle_sha256: str


class SealedBytes:
    def __init__(self, fd, data, sha256, label, limit):
        self.fd, self.data, self.size = fd, data, len(data)
        self.sha256, self.label, self.limit = sha256, label, limit

    @property
    def proc_path(self):
        if self.fd is None:
            raise ValueError(f'{self.label} descriptor is closed')
        require_sealed(self.fd)
        return f'/proc/self/fd/{self.fd}'

    def verify_intact(self):
        if self.fd is None:
            raise ValueError(f'{self.label} descriptor is closed')
        require_sealed(self.fd)
        actual = read_exact_fd(self.fd, self.limit, self.label)
        if actual != self.data or hashlib.sha256(actual).hexdigest() != self.sha256:
            raise ValueError(f'sealed {self.label} content mismatch')

    def close(self):
        if self.fd is not None:
            fd, self.fd = self.fd, None
            os.close(fd)

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc, tb):
        self.close()


def read_bounded(path, limit, label):
    flags = os.O_RDONLY | getattr(os, 'O_NOFOLLOW', 0) | getattr(os, 'O_NONBLOCK', 0)
    try:
        fd = os.open(path, flags)
    except OSError as exc:
        if exc.errno == errno.ELOOP:
            raise ValueError(f'{label} must be a regular file, not a symlink') from exc
        if exc.errno in (errno.EISDIR, errno.ENXIO):
            raise ValueError(f'{label} must be a regular file') from exc
        raise
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode):
            raise ValueError(f'{label} must be a regular file')
        if info.st_size > limit:
            raise ValueError(f'{label} exceeds its size limit')
        chunks = bytearray()
        while len(chunks) <= limit:
            chunk = os.read(fd, min(65536, limit + 1 - len(chunks)))
            if not chunk:
                break
            chunks.extend(chunk)
        if not chunks or len(chunks) > limit:
            raise ValueError(f'invalid {label} size')
        return bytes(chunks)
    finally:
        os.close(fd)


def read_optional_bounded(path, limit, label):
    try:
        return read_bounded(path, limit, label)
    except FileNotFoundError:
        return None


def proc_fd_dir_exists():
    return Path('/proc/self/fd').is_dir()


def require_linux_sealing():
    if (sys.platform != 'linux'
            or not callable(getattr(os, 'memfd_create', None))
            or getattr(os, 'MFD_CLOEXEC', None) is None
            or getattr(os, 'MFD_ALLOW_SEALING', None) is None
            or any(getattr(fcntl, name, None) is None for name in _SEAL_ATTRS)
            or not proc_fd_dir_exists()):
        raise ValueError('Linux sealed descriptors are required for first corpus signing')


def required_seals():
    require_linux_sealing()
    return fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW | fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL


def require_sealed(fd):
    seals = required_seals()
    try:
        actual = fcntl.fcntl(fd, fcntl.F_GET_SEALS)
    except OSError as exc:
        raise ValueError('failed to verify descriptor seals') from exc
    if (actual & seals) != seals:
        raise ValueError('descriptor is not sealed against mutation')


def seal_fd(fd):
    seals = required_seals()
    try:
        fcntl.fcntl(fd, fcntl.F_ADD_SEALS, seals)
    except OSError as exc:
        raise ValueError('failed to seal descriptor') from exc
    require_sealed(fd)


def write_all(fd, data):
    view, offset = memoryview(data), 0
    while offset < len(view):
        written = os.write(fd, view[offset:])
        if written <= 0:
            raise ValueError('short write to sealed descriptor')
        offset += written


def read_exact_fd(fd, limit, label):
    size = os.fstat(fd).st_size
    if size <= 0 or size > limit:
        raise ValueError(f'invalid {label} size')
    data, offset = bytearray(), 0
    while offset <= limit:
        chunk = os.pread(fd, min(65536, limit + 1 - offset), offset)
        if not chunk:
            break
        data.extend(chunk)
        offset += len(chunk)
    if len(data) != size or len(data) > limit:
        raise ValueError(f'invalid {label} size')
    return bytes(data)


def seal_bytes(name, data, limit):
    require_linux_sealing()
    if not isinstance(data, (bytes, bytearray)) or not 0 < len(data) <= limit:
        raise ValueError(f'invalid {name} size')
    raw = bytes(data)
    fd = os.memfd_create(name, os.MFD_CLOEXEC | os.MFD_ALLOW_SEALING)
    try:
        write_all(fd, raw)
        seal_fd(fd)
        if read_exact_fd(fd, limit, name) != raw:
            raise ValueError(f'sealed {name} content mismatch')
        return SealedBytes(fd, raw, hashlib.sha256(raw).hexdigest(), name, limit)
    except Exception:
        os.close(fd)
        raise


def validate_bundle_bytes(data, manifest_sha256):
    if not isinstance(data, (bytes, bytearray)) or not 0 < len(data) <= BUNDLE_LIMIT:
        raise ValueError('invalid bundle size')
    try:
        obj = strict_json(bytes(data).decode('utf-8'), max_depth=900)
    except (ValueError, RecursionError) as exc:
        raise ValueError('invalid bundle JSON') from exc
    if not bundle_shape(obj):
        raise ValueError('unsupported bundle format')
    message_digest = obj['messageSignature'].get('messageDigest')
    if (not isinstance(message_digest, dict) or message_digest.get('algorithm') != 'SHA2_256'
            or not isinstance(message_digest.get('digest'), str)):
        raise ValueError('bundle message digest missing or invalid')
    try:
        signed_digest = base64.b64decode(message_digest['digest'], validate=True)
    except ValueError as exc:
        raise ValueError('invalid bundle message digest encoding') from exc
    if signed_digest != bytes.fromhex(manifest_sha256):
        raise ValueError('bundle message digest differs from sealed manifest')


def verify_published_artifact(raw_manifest, repository, manifest_sha256, manifest_size, bundle_sha256, bundle_size):
    try:
        artifact = strict_json(raw_manifest.decode('utf-8'), max_depth=64)
    except (ValueError, RecursionError) as exc:
        raise ValueError('invalid published OCI manifest JSON') from exc
    if not isinstance(artifact, dict) or artifact.get('artifactType') != CORPUS_ARTIFACT_TYPE:
        raise ValueError('invalid published corpus artifact type')
    annotations = artifact.get('annotations')
    if (not isinstance(annotations, dict)
            or annotations.get('org.opencontainers.image.source') != 'https://github.com/' + repository):
        raise ValueError('published corpus artifact source annotation differs')
    layers = artifact.get('layers')
    if not isinstance(layers, list) or len(layers) != 2:
        raise ValueError('published corpus artifact must contain exactly two layers')
    expected = {
        'manifest.json': (MANIFEST_MEDIA_TYPE, 'sha256:' + manifest_sha256, manifest_size),
        'manifest.sigstore.json': (BUNDLE_MEDIA_TYPE, 'sha256:' + bundle_sha256, bundle_size),
    }
    seen = set()
    for layer in layers:
        if not isinstance(layer, dict):
            raise ValueError('invalid published OCI layer')
        layer_ann = layer.get('annotations')
        title = layer_ann.get('org.opencontainers.image.title') if isinstance(layer_ann, dict) else None
        if title not in expected or title in seen:
            raise ValueError('unexpected published OCI layer title')
        seen.add(title)
        media_type, digest, size = expected[title]
        if layer.get('mediaType') != media_type or layer.get('digest') != digest or layer.get('size') != size:
            raise ValueError(f'published OCI layer digest or metadata mismatch for {title}')
    if seen != set(expected):
        raise ValueError('published corpus artifact layers incomplete')


def _limit_file_size(limit):
    def apply():
        _, hard = resource.getrlimit(resource.RLIMIT_FSIZE)
        target_hard = limit if hard == resource.RLIM_INFINITY else min(limit, hard)
        resource.setrlimit(resource.RLIMIT_FSIZE, (min(limit, target_hard), target_hard))
    return apply


def run_bounded(args, *, cwd, pass_fds=(), max_file_size=None, output_limit=OUTPUT_LIMIT, timeout=COMMAND_TIMEOUT):
    fds = tuple(pass_fds)
    if len(set(fds)) != len(fds) or any(type(fd) is not int or fd <= 2 for fd in fds):
        raise ValueError('invalid inherited descriptor list')
    deadline = time.monotonic() + timeout
    preexec = _limit_file_size(max_file_size) if max_file_size is not None else None
    process = subprocess.Popen(
        args, cwd=cwd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        bufsize=0, pass_fds=fds, close_fds=True, preexec_fn=preexec)
    stdout_buf, stderr_buf = bytearray(), bytearray()
    selector = selectors.DefaultSelector()
    try:
        selector.register(process.stdout, selectors.EVENT_READ, stdout_buf)
        selector.register(process.stderr, selectors.EVENT_READ, stderr_buf)
        while selector.get_map():
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise subprocess.TimeoutExpired(args, timeout, output=bytes(stdout_buf), stderr=bytes(stderr_buf))
            events = selector.select(timeout=remaining)
            if not events and time.monotonic() >= deadline:
                raise subprocess.TimeoutExpired(args, timeout, output=bytes(stdout_buf), stderr=bytes(stderr_buf))
            for key, _ in events:
                buf = key.data
                chunk = os.read(key.fd, min(65536, output_limit + 1 - len(buf)))
                if not chunk:
                    selector.unregister(key.fileobj)
                    continue
                buf.extend(chunk)
                if len(buf) > output_limit:
                    raise ValueError('command output exceeds size limit')
        returncode = process.wait(timeout=max(0.0, deadline - time.monotonic()))
    finally:
        selector.close()
        if process.poll() is None:
            process.kill()
            process.wait()
        process.stdout.close()
        process.stderr.close()
    if returncode != 0:
        raise subprocess.CalledProcessError(returncode, args, output=bytes(stdout_buf), stderr=bytes(stderr_buf))
    return bytes(stdout_buf), bytes(stderr_buf)


def _private_dir(parent, name):
    path = Path(parent) / name
    path.mkdir(mode=0o700, exist_ok=False)
    os.chmod(path, 0o700)
    return path


def publish_sealed(manifest_bytes, target_channel, tag, repository, ref, commit):
    require_listed(repository)
    require_match(r'[0-9a-f]{40}', commit, 'commit')
    if ref != 'refs/heads/main':
        raise ValueError('dispatch corpus release from main')
    require_match(r'[a-z]{2}-[0-9]{8}_[0-9]+', tag, 'corpus tag')
    require_linux_sealing()

    with seal_bytes('corpus-manifest', manifest_bytes, MANIFEST_LIMIT) as sealed_manifest, \
            tempfile.TemporaryDirectory(prefix='corpus-sealed-') as temp_root:
        os.chmod(temp_root, 0o700)
        sign_cwd = _private_dir(temp_root, 'sign')
        verify_cwd = _private_dir(temp_root, 'verify')
        stage_dir = _private_dir(temp_root, 'stage')
        inspect_cwd = _private_dir(temp_root, 'inspect')
        bundle_fd = os.memfd_create('corpus-bundle', os.MFD_CLOEXEC | os.MFD_ALLOW_SEALING)
        sealed_bundle = None
        try:
            sealed_manifest.verify_intact()
            run_bounded(
                ['cosign', 'sign-blob', '--yes', '--bundle', f'/proc/self/fd/{bundle_fd}', sealed_manifest.proc_path],
                cwd=sign_cwd, pass_fds=(sealed_manifest.fd, bundle_fd), max_file_size=BUNDLE_LIMIT)
            if not 0 < os.fstat(bundle_fd).st_size <= BUNDLE_LIMIT:
                raise ValueError('invalid bundle size')
            seal_fd(bundle_fd)
            bundle_bytes = read_exact_fd(bundle_fd, BUNDLE_LIMIT, 'bundle')
            sealed_bundle = SealedBytes(
                bundle_fd, bundle_bytes, hashlib.sha256(bundle_bytes).hexdigest(), 'bundle', BUNDLE_LIMIT)
            bundle_fd = None
            validate_bundle_bytes(sealed_bundle.data, sealed_manifest.sha256)
            sealed_manifest.verify_intact()
            sealed_bundle.verify_intact()

            identity = f'https://github.com/{repository}/.github/workflows/corpus-release.yml@{ref}'
            run_bounded(
                ['cosign', 'verify-blob', '--bundle', sealed_bundle.proc_path,
                 '--certificate-identity', identity, '--certificate-oidc-issuer', OIDC_ISSUER,
                 '--certificate-github-workflow-repository', repository,
                 '--certificate-github-workflow-ref', ref, '--certificate-github-workflow-sha', commit,
                 sealed_manifest.proc_path],
                cwd=verify_cwd, pass_fds=(sealed_manifest.fd, sealed_bundle.fd))
            sealed_manifest.verify_intact()
            sealed_bundle.verify_intact()

            manifest_link, bundle_link = stage_dir / 'manifest.json', stage_dir / 'manifest.sigstore.json'
            manifest_link.symlink_to(sealed_manifest.proc_path)
            bundle_link.symlink_to(sealed_bundle.proc_path)
            if (os.readlink(manifest_link) != sealed_manifest.proc_path
                    or os.readlink(bundle_link) != sealed_bundle.proc_path
                    or {p.name for p in stage_dir.iterdir()} != {'manifest.json', 'manifest.sigstore.json'}):
                raise ValueError('invalid sealed staging directory state')
            run_bounded(
                ['oras', 'push', target_channel + ':' + tag, '--artifact-type', CORPUS_ARTIFACT_TYPE,
                 '--annotation', 'org.opencontainers.image.source=https://github.com/' + repository,
                 'manifest.json:' + MANIFEST_MEDIA_TYPE, 'manifest.sigstore.json:' + BUNDLE_MEDIA_TYPE],
                cwd=stage_dir, pass_fds=(sealed_manifest.fd, sealed_bundle.fd))

            resolved_out, _ = run_bounded(['oras', 'resolve', target_channel + ':' + tag], cwd=inspect_cwd)
            artifact_digest = resolved_out.decode('utf-8').strip()
            require_match(r'sha256:[0-9a-f]{64}', artifact_digest, 'published artifact digest')
            raw_oci, _ = run_bounded(['oras', 'manifest', 'fetch', target_channel + '@' + artifact_digest],
                                     cwd=inspect_cwd)
            if 'sha256:' + hashlib.sha256(raw_oci).hexdigest() != artifact_digest:
                raise ValueError('published OCI manifest digest mismatch')
            verify_published_artifact(
                raw_oci, repository, sealed_manifest.sha256, sealed_manifest.size,
                sealed_bundle.sha256, sealed_bundle.size)
            return PublishedArtifact(artifact_digest, sealed_manifest.sha256, sealed_bundle.sha256)
        finally:
            if sealed_bundle is not None:
                sealed_bundle.close()
            if bundle_fd is not None:
                os.close(bundle_fd)


def advance_production_tag(target_channel, artifact_digest, country):
    require_match(r'sha256:[0-9a-f]{64}', artifact_digest, 'published artifact digest')
    require_match(r'[a-z]{2}', country, 'country')
    with tempfile.TemporaryDirectory(prefix='corpus-tag-') as temp_root:
        os.chmod(temp_root, 0o700)
        run_bounded(['oras', 'tag', target_channel + '@' + artifact_digest, country + '-production'], cwd=temp_root)
