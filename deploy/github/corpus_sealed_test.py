from repositories_test_support import enable_dual_policy as setUpModule

import base64
import fcntl
import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import corpus_sealed

COMMIT = 'a' * 40
REPOSITORY = 'dannyota/trachuan'
CHANNEL = 'ghcr.io/dannyota/trachuan-corpus-release'
TAG = 'vn-20990102_1'
REF = 'refs/heads/main'
SAMPLE_MANIFEST = b'{"country":"vn","kind":"trachuan.corpus-release","rel":"20990102_1","version":1}'


def make_bundle(manifest_bytes, *, media_type=corpus_sealed.BUNDLE_MEDIA_TYPE,
                algorithm='SHA2_256', digest_override=None, include_certificate=True,
                include_tlog=True):
    digest_b64 = digest_override if digest_override is not None else base64.b64encode(
        hashlib.sha256(manifest_bytes).digest()).decode('ascii')
    material = {}
    if include_certificate:
        material['certificate'] = {'rawBytes': base64.b64encode(b'synthetic-cert').decode('ascii')}
    if include_tlog:
        material['tlogEntries'] = []
    return json.dumps({
        'mediaType': media_type,
        'messageSignature': {
            'messageDigest': {'algorithm': algorithm, 'digest': digest_b64},
            'signature': base64.b64encode(b'synthetic-sig').decode('ascii'),
        },
        'verificationMaterial': material,
    }, separators=(',', ':')).encode('utf-8')


def make_oci_manifest(manifest_bytes, bundle_bytes, *, repository=REPOSITORY,
                      artifact_type=corpus_sealed.CORPUS_ARTIFACT_TYPE,
                      manifest_title='manifest.json', bundle_title='manifest.sigstore.json',
                      manifest_media_type=corpus_sealed.MANIFEST_MEDIA_TYPE,
                      bundle_media_type=corpus_sealed.BUNDLE_MEDIA_TYPE,
                      extra_layer=False):
    layers = [
        {
            'mediaType': manifest_media_type,
            'digest': 'sha256:' + hashlib.sha256(manifest_bytes).hexdigest(),
            'size': len(manifest_bytes),
            'annotations': {'org.opencontainers.image.title': manifest_title},
        },
        {
            'mediaType': bundle_media_type,
            'digest': 'sha256:' + hashlib.sha256(bundle_bytes).hexdigest(),
            'size': len(bundle_bytes),
            'annotations': {'org.opencontainers.image.title': bundle_title},
        },
    ]
    if extra_layer:
        layers.append({
            'mediaType': 'application/octet-stream',
            'digest': 'sha256:' + '0' * 64,
            'size': 1,
            'annotations': {'org.opencontainers.image.title': 'extra.bin'},
        })
    return json.dumps({
        'schemaVersion': 2,
        'mediaType': 'application/vnd.oci.image.manifest.v1+json',
        'artifactType': artifact_type,
        'layers': layers,
        'annotations': {'org.opencontainers.image.source': 'https://github.com/' + repository},
    }, separators=(',', ':')).encode('utf-8')


class BoundedReadTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def test_reads_exact_bytes_up_to_limit(self):
        target = self.root / 'manifest.json'
        target.write_bytes(b'x' * 32)
        self.assertEqual(corpus_sealed.read_bounded(target, 32, 'manifest'), b'x' * 32)

    def test_refuses_empty_oversized_symlink_and_directory(self):
        empty = self.root / 'empty.json'
        empty.write_bytes(b'')
        with self.assertRaisesRegex(ValueError, 'size'):
            corpus_sealed.read_bounded(empty, 32, 'manifest')

        oversized = self.root / 'oversized.json'
        oversized.write_bytes(b'x' * 33)
        with self.assertRaisesRegex(ValueError, 'size'):
            corpus_sealed.read_bounded(oversized, 32, 'manifest')

        real = self.root / 'real.json'
        real.write_bytes(b'{}')
        link = self.root / 'link.json'
        link.symlink_to(real)
        with self.assertRaisesRegex(ValueError, 'regular|symlink'):
            corpus_sealed.read_bounded(link, 32, 'manifest')

        subdir = self.root / 'subdir'
        subdir.mkdir()
        with self.assertRaisesRegex(ValueError, 'regular'):
            corpus_sealed.read_bounded(subdir, 32, 'manifest')

    def test_refuses_fifo_without_blocking(self):
        fifo = self.root / 'manifest.json'
        os.mkfifo(fifo)
        code = (
            'import sys\n'
            f'sys.path.insert(0, {str(Path(__file__).resolve().parent)!r})\n'
            'import corpus_sealed\n'
            'try:\n'
            f'    corpus_sealed.read_bounded({str(fifo)!r}, 32, "manifest")\n'
            'except ValueError as exc:\n'
            '    assert "regular file" in str(exc), str(exc)\n'
            '    sys.exit(0)\n'
            'sys.exit(1)\n'
        )
        result = subprocess.run([sys.executable, '-I', '-c', code], capture_output=True, text=True, timeout=3)
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_optional_read_returns_none_when_missing_and_refuses_symlink(self):
        self.assertIsNone(corpus_sealed.read_optional_bounded(self.root / 'missing.json', 32, 'findings'))
        real = self.root / 'real.json'
        real.write_bytes(b'{}')
        link = self.root / 'findings.json'
        link.symlink_to(real)
        with self.assertRaisesRegex(ValueError, 'regular|symlink'):
            corpus_sealed.read_optional_bounded(link, 32, 'findings')


class FailClosedSupportTest(unittest.TestCase):
    def test_non_linux_platform_fails_closed_before_running_commands(self):
        with patch.object(corpus_sealed.sys, 'platform', 'darwin'), \
                patch.object(corpus_sealed.subprocess, 'Popen') as popen:
            with self.assertRaisesRegex(ValueError, 'Linux sealed'):
                corpus_sealed.require_linux_sealing()
            with self.assertRaisesRegex(ValueError, 'Linux sealed'):
                corpus_sealed.seal_bytes('manifest', SAMPLE_MANIFEST, corpus_sealed.MANIFEST_LIMIT)
            with self.assertRaisesRegex(ValueError, 'Linux sealed'):
                corpus_sealed.publish_sealed(SAMPLE_MANIFEST, CHANNEL, TAG, REPOSITORY, REF, COMMIT)
            popen.assert_not_called()

    def test_missing_memfd_or_seal_constants_fail_closed(self):
        with patch.object(corpus_sealed.sys, 'platform', 'linux'), \
                patch.object(corpus_sealed.os, 'memfd_create', None, create=True):
            with self.assertRaisesRegex(ValueError, 'Linux sealed'):
                corpus_sealed.require_linux_sealing()

        with patch.object(corpus_sealed.sys, 'platform', 'linux'), \
                patch.object(corpus_sealed.os, 'memfd_create', lambda *a: 99, create=True), \
                patch.object(corpus_sealed.os, 'MFD_CLOEXEC', 1, create=True), \
                patch.object(corpus_sealed.os, 'MFD_ALLOW_SEALING', 2, create=True), \
                patch.object(corpus_sealed.fcntl, 'F_ADD_SEALS', None, create=True):
            with self.assertRaisesRegex(ValueError, 'Linux sealed'):
                corpus_sealed.require_linux_sealing()


class BundleAndArtifactValidationTest(unittest.TestCase):
    def test_valid_bundle_passes_and_bad_bundles_fail(self):
        manifest_sha = hashlib.sha256(SAMPLE_MANIFEST).hexdigest()
        valid = make_bundle(SAMPLE_MANIFEST)
        corpus_sealed.validate_bundle_bytes(valid, manifest_sha)

        cases = [
            ('empty', b''),
            ('oversized', b' ' * (corpus_sealed.BUNDLE_LIMIT + 1)),
            ('bad_utf8', b'\xff'),
            ('duplicate_key', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","mediaType":"x"}'),
            ('legacy_v02', make_bundle(SAMPLE_MANIFEST, media_type='application/vnd.dev.sigstore.bundle.v0.2+json')),
            ('no_cert', make_bundle(SAMPLE_MANIFEST, include_certificate=False)),
            ('no_tlog', make_bundle(SAMPLE_MANIFEST, include_tlog=False)),
            ('wrong_alg', make_bundle(SAMPLE_MANIFEST, algorithm='SHA2_512')),
            ('wrong_digest', make_bundle(b'{"other":true}')),
            ('bad_base64', make_bundle(SAMPLE_MANIFEST, digest_override='not-base64!!!')),
        ]
        for name, data in cases:
            with self.subTest(name=name), self.assertRaises(ValueError):
                corpus_sealed.validate_bundle_bytes(data, manifest_sha)

    def test_oci_artifact_verification_accepts_exact_pair_and_rejects_mismatches(self):
        bundle = make_bundle(SAMPLE_MANIFEST)
        manifest_sha = hashlib.sha256(SAMPLE_MANIFEST).hexdigest()
        bundle_sha = hashlib.sha256(bundle).hexdigest()
        raw = make_oci_manifest(SAMPLE_MANIFEST, bundle)
        corpus_sealed.verify_published_artifact(raw, REPOSITORY, manifest_sha, len(SAMPLE_MANIFEST), bundle_sha, len(bundle))

        bad_cases = [
            ('wrong_artifact_type', make_oci_manifest(SAMPLE_MANIFEST, bundle, artifact_type='application/vnd.other')),
            ('wrong_source', make_oci_manifest(SAMPLE_MANIFEST, bundle, repository='dntmakers/trachuan')),
            ('wrong_manifest_title', make_oci_manifest(SAMPLE_MANIFEST, bundle, manifest_title='other.json')),
            ('wrong_bundle_title', make_oci_manifest(SAMPLE_MANIFEST, bundle, bundle_title='other.sigstore.json')),
            ('wrong_manifest_media', make_oci_manifest(SAMPLE_MANIFEST, bundle, manifest_media_type='text/plain')),
            ('wrong_bundle_media', make_oci_manifest(SAMPLE_MANIFEST, bundle, bundle_media_type='application/json')),
            ('wrong_manifest_bytes', make_oci_manifest(b'{"tampered":true}', bundle)),
            ('wrong_bundle_bytes', make_oci_manifest(SAMPLE_MANIFEST, bundle + b' ')),
            ('extra_layer', make_oci_manifest(SAMPLE_MANIFEST, bundle, extra_layer=True)),
        ]
        for name, bad_raw in bad_cases:
            with self.subTest(name=name), self.assertRaises(ValueError):
                corpus_sealed.verify_published_artifact(
                    bad_raw, REPOSITORY, manifest_sha, len(SAMPLE_MANIFEST), bundle_sha, len(bundle))


class BoundedSubprocessTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def test_output_limit_refuses_excessive_stdout_and_stderr(self):
        for stream in ('stdout', 'stderr'):
            with self.subTest(stream=stream), self.assertRaisesRegex(ValueError, 'output exceeds'):
                corpus_sealed.run_bounded(
                    [sys.executable, '-I', '-c', f'import sys; sys.{stream}.buffer.write(b"x" * 2048)'],
                    cwd=self.root, output_limit=1024, timeout=15)

    def run_capturing(self, code, **kwargs):
        stderr = io.StringIO()
        with patch.object(sys, 'stderr', stderr):
            try:
                corpus_sealed.run_bounded([sys.executable, '-I', '-c', code], cwd=self.root, **kwargs)
            except (subprocess.CalledProcessError, subprocess.TimeoutExpired, ValueError) as exc:
                return exc, stderr.getvalue()
        self.fail('run_bounded did not raise')

    def test_failing_child_surfaces_stderr_not_stdout(self):
        code = 'import sys; sys.stdout.write("OUT-SECRET"); sys.stderr.write("boom detail"); sys.exit(3)'
        exc, logged = self.run_capturing(code, timeout=15)
        self.assertIsInstance(exc, subprocess.CalledProcessError)
        self.assertIn('boom detail', logged)
        self.assertIn(Path(sys.executable).name, logged.splitlines()[0])
        self.assertNotIn('OUT-SECRET', logged)

    def test_timed_out_child_surfaces_stderr(self):
        code = 'import sys, time; sys.stderr.write("slow detail"); sys.stderr.flush(); time.sleep(30)'
        exc, logged = self.run_capturing(code, timeout=1)
        self.assertIsInstance(exc, subprocess.TimeoutExpired)
        self.assertIn('slow detail', logged)

    def test_logged_stderr_stays_within_the_cap(self):
        code = 'import sys; sys.stderr.write("q" * 600); sys.exit(2)'
        exc, logged = self.run_capturing(code, timeout=15, output_limit=1024)
        self.assertIsInstance(exc, subprocess.CalledProcessError)
        self.assertEqual(logged.count('q'), 600)
        code = 'import sys; sys.stderr.write("z" * 4096); sys.exit(2)'
        exc, logged = self.run_capturing(code, timeout=15, output_limit=1024)
        self.assertIsInstance(exc, ValueError)
        self.assertLessEqual(logged.count('z'), 1024)

    def test_successful_child_logs_nothing(self):
        stderr = io.StringIO()
        with patch.object(sys, 'stderr', stderr):
            corpus_sealed.run_bounded(
                [sys.executable, '-I', '-c', 'import sys; sys.stderr.write("warn")'], cwd=self.root, timeout=15)
        self.assertEqual(stderr.getvalue(), '')

    def test_pass_fds_does_not_leak_unrelated_parent_descriptors(self):
        secret = self.root / 'secret.txt'
        secret.write_bytes(b'unshared')
        leaked_fd = os.open(secret, os.O_RDONLY)
        self.addCleanup(os.close, leaked_fd)
        keep = self.root / 'keep.txt'
        keep.write_bytes(b'shared')
        keep_fd = os.open(keep, os.O_RDONLY)
        self.addCleanup(os.close, keep_fd)

        code = (
            'import os, sys\n'
            'keep_fd, leaked_fd = int(sys.argv[1]), int(sys.argv[2])\n'
            'assert os.pread(keep_fd, 16, 0) == b"shared"\n'
            'try:\n'
            '    os.fstat(leaked_fd)\n'
            'except OSError:\n'
            '    pass\n'
            'else:\n'
            '    raise AssertionError("leaked fd visible in child")\n'
        )
        corpus_sealed.run_bounded(
            [sys.executable, '-I', '-c', code, str(keep_fd), str(leaked_fd)],
            cwd=self.root, pass_fds=(keep_fd,), timeout=15)

    def test_rlimit_fsize_caps_child_output_file(self):
        target = self.root / 'out.bin'
        fd = os.open(target, os.O_RDWR | os.O_CREAT | os.O_TRUNC, 0o600)
        self.addCleanup(os.close, fd)
        code = (
            'import os, sys\n'
            'fd = int(sys.argv[1])\n'
            'os.write(fd, b"x" * (128 * 1024))\n'
            'os.write(fd, b"x")\n'
        )
        with self.assertRaises(subprocess.CalledProcessError):
            corpus_sealed.run_bounded(
                [sys.executable, '-I', '-c', code, str(fd)],
                cwd=self.root, pass_fds=(fd,), max_file_size=64 * 1024, timeout=15)
        self.assertLessEqual(os.fstat(fd).st_size, 64 * 1024)


class FakeLinuxMemfdHarness:
    SEALS = 0x0F

    def __init__(self, root, *, fail_seal_call=None, incomplete_seals=False):
        self.root = Path(root)
        self.seals = {}
        self.files = {}
        self.open_fds = set()
        self.events = []
        self.seal_calls = 0
        self.fail_seal_call = fail_seal_call
        self.incomplete_seals = incomplete_seals

    def memfd_create(self, name, flags):
        self.events.append(('memfd_create', name, flags))
        path = self.root / f'memfd-{len(self.files)}-{name}'
        fd = os.open(path, os.O_RDWR | os.O_CREAT | os.O_EXCL, 0o600)
        self.seals[fd] = 0
        self.files[fd] = path
        self.open_fds.add(fd)
        return fd

    def fcntl_call(self, fd, op, arg=0):
        if op == 1033:
            self.seal_calls += 1
            self.events.append(('seal', fd, arg))
            if self.fail_seal_call == self.seal_calls:
                raise PermissionError('simulated seal failure')
            self.seals[fd] = (arg & ~0x01) if self.incomplete_seals else (self.seals.get(fd, 0) | arg)
            return 0
        if op == 1034:
            return self.seals.get(fd, 0)
        raise AssertionError(f'unexpected fcntl op {op}')

    def close(self, fd):
        self.open_fds.discard(fd)
        return self._real_close(fd)

    def patches(self):
        self._real_close = os.close
        return [
            patch.object(corpus_sealed.sys, 'platform', 'linux'),
            patch.object(corpus_sealed.os, 'memfd_create', self.memfd_create, create=True),
            patch.object(corpus_sealed.os, 'MFD_CLOEXEC', 0x0001, create=True),
            patch.object(corpus_sealed.os, 'MFD_ALLOW_SEALING', 0x0002, create=True),
            patch.object(corpus_sealed.os, 'close', self.close),
            patch.object(corpus_sealed.fcntl, 'F_ADD_SEALS', 1033, create=True),
            patch.object(corpus_sealed.fcntl, 'F_GET_SEALS', 1034, create=True),
            patch.object(corpus_sealed.fcntl, 'F_SEAL_SEAL', 0x01, create=True),
            patch.object(corpus_sealed.fcntl, 'F_SEAL_SHRINK', 0x02, create=True),
            patch.object(corpus_sealed.fcntl, 'F_SEAL_GROW', 0x04, create=True),
            patch.object(corpus_sealed.fcntl, 'F_SEAL_WRITE', 0x08, create=True),
            patch.object(corpus_sealed.fcntl, 'fcntl', self.fcntl_call),
            patch.object(corpus_sealed, 'proc_fd_dir_exists', return_value=True),
        ]


def push_json(digest):
    return json.dumps({'reference': 'ghcr.io/x@' + digest, 'mediaType': 'application/vnd.oci.image.manifest.v1+json',
                       'digest': digest, 'size': 1, 'referenceAsTags': ['x:y']}).encode()


class PublishSealedOrderingAndCleanupTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def run_with_harness(self, harness, runner):
        patches = harness.patches() + [patch.object(corpus_sealed, 'run_bounded', side_effect=runner)]
        for p in patches:
            p.start()
            self.addCleanup(p.stop)
        return corpus_sealed.publish_sealed(SAMPLE_MANIFEST, CHANNEL, TAG, REPOSITORY, REF, COMMIT)

    def test_frameworks_sealed_handoff_uses_frameworks_identity(self):
        harness = FakeLinuxMemfdHarness(self.root)
        bundle = make_bundle(SAMPLE_MANIFEST)
        raw_oci = make_oci_manifest(SAMPLE_MANIFEST, bundle)
        artifact_digest = 'sha256:' + hashlib.sha256(raw_oci).hexdigest()
        seen = []
        def fake_run(args, *, cwd, pass_fds=(), **kwargs):
            seen.append(args[:2])
            if args[:2] == ['cosign', 'sign-blob']:
                self.assertEqual(os.pread(pass_fds[0], len(SAMPLE_MANIFEST), 0), SAMPLE_MANIFEST)
                os.write(pass_fds[1], bundle)
                return b'', b''
            if args[:2] == ['cosign', 'verify-blob']:
                self.assertEqual(args[args.index('--certificate-identity') + 1],
                                 f'https://github.com/{REPOSITORY}/.github/workflows/frameworks-release.yml@{REF}')
                return b'', b''
            if args[:2] == ['oras', 'push']:
                return push_json(artifact_digest), b''
            if args[:3] == ['oras', 'manifest', 'fetch']:
                return raw_oci, b''
            self.fail('unexpected command')
        patches = harness.patches() + [patch.object(corpus_sealed, 'run_bounded', side_effect=fake_run)]
        for item in patches:
            item.start()
            self.addCleanup(item.stop)
        result = corpus_sealed.publish_sealed(SAMPLE_MANIFEST, CHANNEL, 'frameworks-20990102', REPOSITORY, REF, COMMIT,
                                               workflow='frameworks-release.yml')
        self.assertEqual(result.artifact_digest, artifact_digest)
        self.assertEqual(seen, [['cosign', 'sign-blob'], ['cosign', 'verify-blob'], ['oras', 'push'], ['oras', 'manifest']])

    def test_seals_manifest_and_bundle_before_verify_and_cleans_up(self):
        harness = FakeLinuxMemfdHarness(self.root)
        bundle = make_bundle(SAMPLE_MANIFEST)
        oci_raw = make_oci_manifest(SAMPLE_MANIFEST, bundle)
        oci_digest = 'sha256:' + hashlib.sha256(oci_raw).hexdigest()
        observed = []
        staging_dirs = []

        def fake_run(args, *, cwd, pass_fds=(), max_file_size=None, output_limit=corpus_sealed.OUTPUT_LIMIT,
                     timeout=corpus_sealed.COMMAND_TIMEOUT):
            self.assertEqual(stat.S_IMODE(Path(cwd).stat().st_mode), 0o700)
            staging_dirs.append(Path(cwd))
            observed.append((args[:2], tuple(pass_fds), max_file_size, Path(cwd)))
            if args[:2] == ['cosign', 'sign-blob']:
                manifest_fd, bundle_fd = pass_fds
                self.assertEqual(harness.seals[manifest_fd], harness.SEALS)
                self.assertEqual(harness.seals[bundle_fd], 0)
                self.assertEqual(max_file_size, corpus_sealed.BUNDLE_LIMIT)
                self.assertEqual(args[-2:], [f'/proc/self/fd/{bundle_fd}', f'/proc/self/fd/{manifest_fd}'])
                os.write(bundle_fd, bundle)
                return b'', b''
            if args[:2] == ['cosign', 'verify-blob']:
                manifest_fd, bundle_fd = pass_fds
                self.assertEqual(harness.seals[manifest_fd], harness.SEALS)
                self.assertEqual(harness.seals[bundle_fd], harness.SEALS)
                self.assertIsNone(max_file_size)
                self.assertEqual(args[args.index('--bundle') + 1], f'/proc/self/fd/{bundle_fd}')
                self.assertEqual(args[-1], f'/proc/self/fd/{manifest_fd}')
                self.assertEqual(args[args.index('--certificate-identity') + 1],
                                 f'https://github.com/{REPOSITORY}/.github/workflows/corpus-release.yml@{REF}')
                self.assertEqual(args[args.index('--certificate-oidc-issuer') + 1], corpus_sealed.OIDC_ISSUER)
                self.assertEqual(args[args.index('--certificate-github-workflow-repository') + 1], REPOSITORY)
                self.assertEqual(args[args.index('--certificate-github-workflow-ref') + 1], REF)
                self.assertEqual(args[args.index('--certificate-github-workflow-sha') + 1], COMMIT)
                return b'', b''
            if args[:2] == ['oras', 'push']:
                manifest_fd, bundle_fd = pass_fds
                self.assertEqual(harness.seals[manifest_fd], harness.SEALS)
                self.assertEqual(harness.seals[bundle_fd], harness.SEALS)
                stage = Path(cwd)
                self.assertEqual({p.name for p in stage.iterdir()}, {'manifest.json', 'manifest.sigstore.json'})
                self.assertEqual(os.readlink(stage / 'manifest.json'), f'/proc/self/fd/{manifest_fd}')
                self.assertEqual(os.readlink(stage / 'manifest.sigstore.json'), f'/proc/self/fd/{bundle_fd}')
                self.assertEqual(args[args.index('--format') + 1], 'json')
                self.assertEqual(args[-2:], ['manifest.json:application/json',
                                             'manifest.sigstore.json:' + corpus_sealed.BUNDLE_MEDIA_TYPE])
                return push_json(oci_digest), b''
            if args[:3] == ['oras', 'manifest', 'fetch']:
                self.assertEqual(pass_fds, ())
                self.assertEqual(args, ['oras', 'manifest', 'fetch', f'{CHANNEL}@{oci_digest}'])
                return oci_raw, b''
            raise AssertionError(f'unexpected command: {args}')

        result = self.run_with_harness(harness, fake_run)
        self.assertEqual(result.artifact_digest, oci_digest)
        self.assertEqual(result.manifest_sha256, hashlib.sha256(SAMPLE_MANIFEST).hexdigest())
        self.assertEqual(result.bundle_sha256, hashlib.sha256(bundle).hexdigest())
        self.assertEqual([item[0] for item in observed], [
            ['cosign', 'sign-blob'],
            ['cosign', 'verify-blob'],
            ['oras', 'push'],
            ['oras', 'manifest'],
        ])
        self.assertEqual(harness.open_fds, set())
        for directory in staging_dirs:
            self.assertFalse(directory.exists())

    def publish_with_push_output(self, push_output, fetched=None):
        harness = FakeLinuxMemfdHarness(Path(tempfile.mkdtemp(dir=self.root)))
        bundle = make_bundle(SAMPLE_MANIFEST)
        oci_raw = make_oci_manifest(SAMPLE_MANIFEST, bundle)
        calls = []

        def fake_run(args, *, cwd, pass_fds=(), **kw):
            calls.append(args[:3])
            if args[:2] == ['cosign', 'sign-blob']:
                os.write(pass_fds[1], bundle)
                return b'', b''
            if args[:2] == ['cosign', 'verify-blob']:
                return b'', b''
            if args[:2] == ['oras', 'push']:
                return push_output(oci_raw), b''
            if args[:3] == ['oras', 'manifest', 'fetch']:
                return (oci_raw if fetched is None else fetched), b''
            raise AssertionError(args)

        try:
            return self.run_with_harness(harness, fake_run), calls
        finally:
            self.assertEqual(harness.open_fds, set())

    def test_digest_comes_from_push_output_without_resolve(self):
        result, calls = self.publish_with_push_output(
            lambda raw: push_json('sha256:' + hashlib.sha256(raw).hexdigest()))
        self.assertFalse(any(call[:2] == ['oras', 'resolve'] for call in calls))
        self.assertTrue(result.artifact_digest.startswith('sha256:'))

    def test_malformed_push_output_refuses(self):
        good = 'sha256:' + 'a' * 64
        outputs = [b'', b'not json', b'[]', b'{}', json.dumps({'digest': None}).encode(),
                   json.dumps({'digest': 'a' * 64}).encode(), json.dumps({'digest': 'sha256:' + 'A' * 64}).encode(),
                   json.dumps({'digest': good + '\n'}).encode(), json.dumps({'digest': good[:-1]}).encode(),
                   b'{"digest": "' + good.encode() + b'", "digest": "' + good.encode() + b'"}',
                   push_json(good) + b'\n' + push_json(good)]
        for output in outputs:
            with self.subTest(output=output):
                with self.assertRaises(ValueError):
                    self.publish_with_push_output(lambda raw, output=output: output)

    def test_fetched_manifest_must_hash_to_the_pushed_digest(self):
        other = make_oci_manifest(b'{"other":true}', make_bundle(SAMPLE_MANIFEST))
        with self.assertRaisesRegex(ValueError, 'digest mismatch'):
            self.publish_with_push_output(
                lambda raw: push_json('sha256:' + hashlib.sha256(raw).hexdigest()), fetched=other)

    def test_seal_failure_refuses_and_closes_fds(self):
        harness = FakeLinuxMemfdHarness(self.root, fail_seal_call=1)
        calls = []
        with self.assertRaises(ValueError):
            self.run_with_harness(harness, lambda *a, **kw: calls.append(a))
        self.assertEqual(calls, [])
        self.assertEqual(harness.open_fds, set())

    def test_bundle_seal_failure_refuses_before_verify_and_cleans_up(self):
        harness = FakeLinuxMemfdHarness(self.root, fail_seal_call=2)
        bundle = make_bundle(SAMPLE_MANIFEST)
        seen = []
        dirs = []

        def fake_run(args, *, cwd, pass_fds=(), **kw):
            seen.append(args[:2])
            dirs.append(Path(cwd))
            if args[:2] == ['cosign', 'sign-blob']:
                os.write(pass_fds[1], bundle)
                return b'', b''
            raise AssertionError(f'should not reach {args}')

        with self.assertRaises(ValueError):
            self.run_with_harness(harness, fake_run)
        self.assertEqual(seen, [['cosign', 'sign-blob']])
        self.assertEqual(harness.open_fds, set())
        for directory in dirs:
            self.assertFalse(directory.exists())

    def test_wrong_pushed_layer_refuses_and_cleans_up(self):
        harness = FakeLinuxMemfdHarness(self.root)
        bundle = make_bundle(SAMPLE_MANIFEST)
        tampered_oci = make_oci_manifest(b'{"tampered":true}', bundle)
        tampered_digest = 'sha256:' + hashlib.sha256(tampered_oci).hexdigest()
        dirs = []

        def fake_run(args, *, cwd, pass_fds=(), **kw):
            dirs.append(Path(cwd))
            if args[:2] == ['cosign', 'sign-blob']:
                os.write(pass_fds[1], bundle)
                return b'', b''
            if args[:2] == ['cosign', 'verify-blob']:
                return b'', b''
            if args[:2] == ['oras', 'push']:
                return push_json(tampered_digest), b''
            if args[:3] == ['oras', 'manifest', 'fetch']:
                return tampered_oci, b''
            raise AssertionError(args)

        with self.assertRaisesRegex(ValueError, 'layer|digest|mismatch'):
            self.run_with_harness(harness, fake_run)
        self.assertEqual(harness.open_fds, set())
        for directory in dirs:
            self.assertFalse(directory.exists())


class PublishAndPromoteTest(unittest.TestCase):
    DIGEST = 'sha256:' + 'd' * 64

    def promote(self, sequence=8, production_sequence=7, published_error=None, resolved=None):
        published = corpus_sealed.PublishedArtifact(self.DIGEST, 'e' * 64, 'f' * 64)
        commands = []

        def fake_run(args, *, cwd, pass_fds=(), **kw):
            commands.append(list(args))
            self.assertEqual(stat.S_IMODE(Path(cwd).stat().st_mode), 0o700)
            if args[:2] == ['oras', 'resolve']:
                return ((resolved or self.DIGEST) + '\n').encode(), b''
            if args[:2] == ['oras', 'tag']:
                return b'', b''
            raise AssertionError(args)

        with patch.object(corpus_sealed, 'publish_sealed', side_effect=published_error,
                          return_value=published) as sealed, \
                patch.object(corpus_sealed, 'run_bounded', side_effect=fake_run), \
                patch('sys.stdout', io.StringIO()):
            result = corpus_sealed.publish_and_promote(SAMPLE_MANIFEST, CHANNEL, 'vn', '20990102_1', REPOSITORY, REF,
                                                       COMMIT, sequence, production_sequence)
        sealed.assert_called_once_with(SAMPLE_MANIFEST, CHANNEL, TAG, REPOSITORY, REF, COMMIT)
        return result, commands

    def test_higher_sequence_checks_the_tag_then_moves_production_by_the_pushed_digest(self):
        result, commands = self.promote()
        self.assertEqual(result.artifact_digest, self.DIGEST)
        self.assertEqual(commands, [['oras', 'resolve', CHANNEL + ':' + TAG],
                                    ['oras', 'tag', CHANNEL + '@' + self.DIGEST, 'vn-production']])

    def test_sequence_not_above_production_leaves_production(self):
        for sequence in (7, 6):
            with self.subTest(sequence=sequence):
                _, commands = self.promote(sequence=sequence)
                self.assertEqual(commands, [['oras', 'resolve', CHANNEL + ':' + TAG]])

    def test_failed_read_back_stops_before_production_moves(self):
        commands = []
        with patch.object(corpus_sealed, 'publish_sealed',
                          side_effect=ValueError('published OCI manifest digest mismatch')), \
                patch.object(corpus_sealed, 'run_bounded', side_effect=lambda args, **kw: commands.append(args)), \
                self.assertRaisesRegex(ValueError, 'digest mismatch'):
            corpus_sealed.publish_and_promote(SAMPLE_MANIFEST, CHANNEL, 'vn', '20990102_1', REPOSITORY, REF, COMMIT, 8, 7)
        self.assertEqual(commands, [])

    def test_moved_release_tag_stops_before_production_moves(self):
        for resolved in ('sha256:' + 'c' * 64, 'sha256:' + 'D' * 64, 'not a digest'):
            with self.subTest(resolved=resolved), self.assertRaisesRegex(ValueError, 'release tag'):
                self.promote(resolved=resolved)


@unittest.skipUnless(sys.platform == 'linux', 'Linux memfd/fcntl sealing required')
class LinuxKernelSealedProofTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def test_real_memfd_seals_block_all_six_mutations_and_child_writes(self):
        with corpus_sealed.seal_bytes('manifest', SAMPLE_MANIFEST, corpus_sealed.MANIFEST_LIMIT) as sealed:
            corpus_sealed.require_sealed(sealed.fd)
            blocked = 0
            for op in (
                lambda: os.pwrite(sealed.fd, b'x', 0),
                lambda: os.ftruncate(sealed.fd, 0),
                lambda: os.ftruncate(sealed.fd, len(SAMPLE_MANIFEST) + 1),
            ):
                with self.assertRaises(PermissionError):
                    op()
                blocked += 1
            self.assertEqual(blocked, 3)

            code = (
                'import os, sys\n'
                'p = f"/proc/self/fd/{int(sys.argv[1])}"\n'
                'try:\n'
                '    fd = os.open(p, os.O_WRONLY | os.O_TRUNC)\n'
                'except PermissionError:\n'
                '    pass\n'
                'else:\n'
                '    os.close(fd)\n'
                '    raise AssertionError("O_TRUNC succeeded on sealed memfd")\n'
                'fd = os.open(p, os.O_RDWR)\n'
                'try:\n'
                '    for op in (\n'
                '        lambda: os.write(fd, b"x"),\n'
                '        lambda: os.pwrite(fd, b"x", 0),\n'
                '        lambda: os.ftruncate(fd, 0),\n'
                '        lambda: os.ftruncate(fd, 999),\n'
                '    ):\n'
                '        try:\n'
                '            op()\n'
                '        except PermissionError:\n'
                '            pass\n'
                '        else:\n'
                '            raise AssertionError("mutation succeeded through child reopen")\n'
                'finally:\n'
                '    os.close(fd)\n'
            )
            corpus_sealed.run_bounded(
                [sys.executable, '-I', '-c', code, str(sealed.fd)],
                cwd=self.root, pass_fds=(sealed.fd,), timeout=15)

    def _run_linux_handoff(self, real_oras=None):
        run_root = Path(tempfile.mkdtemp(dir=self.root, prefix='handoff-'))
        bin_dir = run_root / 'bin'
        bin_dir.mkdir(mode=0o700)
        layout = run_root / 'oci-layout'
        log = run_root / 'handoff.jsonl'
        if real_oras is None:
            real_oras = shutil.which('oras')

        cosign_script = bin_dir / 'cosign'
        cosign_script.write_text(f'''#!{sys.executable}
import base64, fcntl, hashlib, json, os, sys
from pathlib import Path

log_path = Path({str(log)!r})
cmd = sys.argv[1]
fd_targets = {{}}
for name in os.listdir('/proc/self/fd'):
    if name.isdigit():
        try:
            fd_targets[int(name)] = os.readlink(f'/proc/self/fd/{{name}}')
        except OSError:
            pass
record = {{'tool': 'cosign', 'cmd': cmd, 'argv': sys.argv[1:], 'cwd': os.getcwd(), 'fd_targets': fd_targets}}

if cmd == 'sign-blob':
    bpath = sys.argv[sys.argv.index('--bundle') + 1]
    mpath = sys.argv[-1]
    assert bpath.startswith('/proc/self/fd/') and mpath.startswith('/proc/self/fd/')
    mfd, bfd = int(mpath.rsplit('/', 1)[1]), int(bpath.rsplit('/', 1)[1])
    data = Path(mpath).read_bytes()
    seals = fcntl.fcntl(mfd, fcntl.F_GET_SEALS)
    req = fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW | fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL
    assert (seals & req) == req
    assert fcntl.fcntl(bfd, fcntl.F_GET_SEALS) == 0
    bundle = json.dumps({{
        'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
        'messageSignature': {{
            'messageDigest': {{'algorithm': 'SHA2_256', 'digest': base64.b64encode(hashlib.sha256(data).digest()).decode()}},
            'signature': base64.b64encode(b'synthetic-sig:' + hashlib.sha256(data).digest()).decode(),
        }},
        'verificationMaterial': {{'certificate': {{'rawBytes': base64.b64encode(b'cert').decode()}}, 'tlogEntries': []}},
    }}, separators=(',', ':')).encode()
    Path(bpath).write_bytes(bundle)
    record['manifest_sha256'] = hashlib.sha256(data).hexdigest()
    record['bundle_sha256'] = hashlib.sha256(bundle).hexdigest()
elif cmd == 'verify-blob':
    bpath = sys.argv[sys.argv.index('--bundle') + 1]
    mpath = sys.argv[-1]
    assert bpath.startswith('/proc/self/fd/') and mpath.startswith('/proc/self/fd/')
    mfd, bfd = int(mpath.rsplit('/', 1)[1]), int(bpath.rsplit('/', 1)[1])
    req = fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW | fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL
    assert (fcntl.fcntl(mfd, fcntl.F_GET_SEALS) & req) == req
    assert (fcntl.fcntl(bfd, fcntl.F_GET_SEALS) & req) == req
    data = Path(mpath).read_bytes()
    bundle = json.loads(Path(bpath).read_bytes())
    assert base64.b64decode(bundle['messageSignature']['messageDigest']['digest'], validate=True) == hashlib.sha256(data).digest()
    record['manifest_sha256'] = hashlib.sha256(data).hexdigest()
    record['bundle_sha256'] = hashlib.sha256(Path(bpath).read_bytes()).hexdigest()
else:
    sys.exit(2)

with log_path.open('a') as handle:
    handle.write(json.dumps(record) + '\\n')
''')
        cosign_script.chmod(0o755)

        oras_script = bin_dir / 'oras'
        oras_script.write_text(f'''#!{sys.executable}
import fcntl, hashlib, json, os, subprocess, sys
from pathlib import Path

layout = Path({str(layout)!r})
log_path = Path({str(log)!r})
real_oras = {real_oras!r}
args = sys.argv[1:]
fd_targets = {{}}
for name in os.listdir('/proc/self/fd'):
    if name.isdigit():
        try:
            fd_targets[int(name)] = os.readlink(f'/proc/self/fd/{{name}}')
        except OSError:
            pass
with log_path.open('a') as handle:
    handle.write(json.dumps({{'tool': 'oras', 'argv': args, 'cwd': os.getcwd(), 'fd_targets': fd_targets}}) + '\\n')

def local_ref(ref):
    if '@' in ref:
        return str(layout) + '@' + ref.split('@', 1)[1]
    return str(layout) + ':' + ref.rsplit(':', 1)[1]

if real_oras:
    required_fds = ()
    if args[0] == 'push':
        fds = []
        req = fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW | fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL
        for spec in args[-2:]:
            name = spec.split(':', 1)[0]
            link = os.readlink(name)
            assert link.startswith('/proc/self/fd/')
            fd = int(link.rsplit('/', 1)[1])
            assert (fcntl.fcntl(fd, fcntl.F_GET_SEALS) & req) == req
            fds.append(fd)
        required_fds = tuple(fds)
        cmd = [real_oras, 'push', '--oci-layout', local_ref(args[1]), *args[2:]]
    elif args[:2] == ['manifest', 'fetch']:
        cmd = [real_oras, 'manifest', 'fetch', '--oci-layout', local_ref(args[2])]
    elif args[0] == 'tag':
        cmd = [real_oras, 'tag', '--oci-layout', local_ref(args[1]), *args[2:]]
    else:
        sys.exit(2)
    sys.exit(subprocess.run(cmd, pass_fds=required_fds, close_fds=True).returncode)

blobs = layout / 'blobs' / 'sha256'
blobs.mkdir(parents=True, exist_ok=True)
(layout / 'oci-layout').write_text(json.dumps({{'imageLayoutVersion': '1.0.0'}}))
index_path = layout / 'index.json'
index = json.loads(index_path.read_text()) if index_path.exists() else {{'schemaVersion': 2, 'manifests': []}}

def put_blob(data):
    h = hashlib.sha256(data).hexdigest()
    (blobs / h).write_bytes(data)
    return 'sha256:' + h, len(data)

if args[0] == 'push':
    tag = args[1].rsplit(':', 1)[1]
    artifact_type = args[args.index('--artifact-type') + 1]
    source = args[args.index('--annotation') + 1].split('=', 1)[1]
    layers = []
    for spec in args[-2:]:
        name, media_type = spec.split(':', 1)
        p = Path(name)
        assert p.is_symlink() and os.readlink(p).startswith('/proc/self/fd/')
        fd = int(os.readlink(p).rsplit('/', 1)[1])
        req = fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW | fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL
        assert (fcntl.fcntl(fd, fcntl.F_GET_SEALS) & req) == req
        data = p.read_bytes()
        digest, size = put_blob(data)
        layers.append({{'mediaType': media_type, 'digest': digest, 'size': size,
                        'annotations': {{'org.opencontainers.image.title': name}}}})
    empty_d, empty_s = put_blob(b'{{}}')
    mf = json.dumps({{
        'schemaVersion': 2,
        'mediaType': 'application/vnd.oci.image.manifest.v1+json',
        'artifactType': artifact_type,
        'config': {{'mediaType': 'application/vnd.oci.empty.v1+json', 'digest': empty_d, 'size': empty_s}},
        'layers': layers,
        'annotations': {{'org.opencontainers.image.source': source}},
    }}, separators=(',', ':')).encode()
    mf_digest, mf_size = put_blob(mf)
    index['manifests'] = [m for m in index['manifests'] if m.get('annotations', {{}}).get('org.opencontainers.image.ref.name') != tag]
    index['manifests'].append({{'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': mf_digest, 'size': mf_size,
                               'annotations': {{'org.opencontainers.image.ref.name': tag}}}})
    index_path.write_text(json.dumps(index))
    assert args[args.index('--format') + 1] == 'json'
    print(json.dumps({{'digest': mf_digest, 'size': mf_size}}))
elif args[:2] == ['manifest', 'fetch']:
    digest = args[2].split('@', 1)[1].split(':', 1)[1]
    sys.stdout.buffer.write((blobs / digest).read_bytes())
elif args[0] == 'tag':
    digest = args[1].split('@', 1)[1]
    new_tag = args[2]
    size = (blobs / digest.split(':', 1)[1]).stat().st_size
    index['manifests'] = [m for m in index['manifests'] if m.get('annotations', {{}}).get('org.opencontainers.image.ref.name') != new_tag]
    index['manifests'].append({{'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': digest, 'size': size,
                               'annotations': {{'org.opencontainers.image.ref.name': new_tag}}}})
    index_path.write_text(json.dumps(index))
else:
    sys.exit(2)
''')
        oras_script.chmod(0o755)

        decoy = run_root / 'decoy.txt'
        decoy.write_bytes(b'must-not-leak')
        decoy_fd = os.open(decoy, os.O_RDONLY)
        self.addCleanup(os.close, decoy_fd)

        with patch.dict(os.environ, {'PATH': f"{bin_dir}{os.pathsep}{os.environ['PATH']}"}):
            result = corpus_sealed.publish_sealed(SAMPLE_MANIFEST, CHANNEL, TAG, REPOSITORY, REF, COMMIT)

        entries = [json.loads(line) for line in log.read_text().splitlines()]
        self.assertEqual([e['tool'] for e in entries], ['cosign', 'cosign', 'oras', 'oras'])
        for entry in entries:
            targets = list(entry['fd_targets'].values())
            self.assertFalse(any(str(decoy) in target for target in targets))
            extra = {int(fd): target for fd, target in entry['fd_targets'].items()
                     if int(fd) > 2 and target != '/proc/self/fd'}
            if entry['tool'] == 'cosign' or entry['argv'][0] == 'push':
                self.assertEqual(len(extra), 2)
                self.assertTrue(all('memfd:corpus-' in target for target in extra.values()))
            else:
                self.assertEqual(extra, {})
        index = json.loads((layout / 'index.json').read_text())
        artifact_digest = index['manifests'][0]['digest']
        self.assertEqual(result.artifact_digest, artifact_digest)
        manifest_obj = json.loads((layout / 'blobs/sha256' / artifact_digest.split(':')[1]).read_text())
        by_title = {layer['annotations']['org.opencontainers.image.title']: layer for layer in manifest_obj['layers']}
        self.assertEqual(set(by_title), {'manifest.json', 'manifest.sigstore.json'})
        self.assertEqual((layout / 'blobs/sha256' / by_title['manifest.json']['digest'].split(':')[1]).read_bytes(),
                         SAMPLE_MANIFEST)
        bundle_bytes = (layout / 'blobs/sha256' / by_title['manifest.sigstore.json']['digest'].split(':')[1]).read_bytes()
        self.assertEqual(hashlib.sha256(bundle_bytes).hexdigest(), result.bundle_sha256)

    def test_real_linux_sealed_handoff_to_synthetic_oci_layout(self):
        self._run_linux_handoff()

    def test_installed_oras_subprocess_inherits_only_required_sealed_fds(self):
        downstream_log = self.root / 'installed-oras.jsonl'
        installed_oras = self.root / 'installed-oras'
        installed_oras.write_text(f'''#!{sys.executable}
import fcntl, hashlib, json, os, sys
from pathlib import Path

log_path = Path({str(downstream_log)!r})
args = sys.argv[1:]
fd_targets = {{}}
for name in os.listdir('/proc/self/fd'):
    if name.isdigit():
        try:
            fd_targets[int(name)] = os.readlink(f'/proc/self/fd/{{name}}')
        except OSError:
            pass
with log_path.open('a') as handle:
    handle.write(json.dumps({{'argv': args, 'fd_targets': fd_targets}}) + '\\n')

layout_arg = args[args.index('--oci-layout') + 1]
if '@' in layout_arg:
    layout = Path(layout_arg.split('@', 1)[0])
else:
    layout = Path(layout_arg.rsplit(':', 1)[0])
blobs = layout / 'blobs' / 'sha256'
blobs.mkdir(parents=True, exist_ok=True)
(layout / 'oci-layout').write_text(json.dumps({{'imageLayoutVersion': '1.0.0'}}))
index_path = layout / 'index.json'
index = json.loads(index_path.read_text()) if index_path.exists() else {{'schemaVersion': 2, 'manifests': []}}

def put_blob(data):
    h = hashlib.sha256(data).hexdigest()
    (blobs / h).write_bytes(data)
    return 'sha256:' + h, len(data)

if args[0] == 'push':
    tag = layout_arg.rsplit(':', 1)[1]
    artifact_type = args[args.index('--artifact-type') + 1]
    source = args[args.index('--annotation') + 1].split('=', 1)[1]
    layers = []
    for spec in args[-2:]:
        name, media_type = spec.split(':', 1)
        data = Path(name).read_bytes()
        digest, size = put_blob(data)
        layers.append({{'mediaType': media_type, 'digest': digest, 'size': size,
                        'annotations': {{'org.opencontainers.image.title': name}}}})
    empty_d, empty_s = put_blob(b'{{}}')
    mf = json.dumps({{
        'schemaVersion': 2,
        'mediaType': 'application/vnd.oci.image.manifest.v1+json',
        'artifactType': artifact_type,
        'config': {{'mediaType': 'application/vnd.oci.empty.v1+json', 'digest': empty_d, 'size': empty_s}},
        'layers': layers,
        'annotations': {{'org.opencontainers.image.source': source}},
    }}, separators=(',', ':')).encode()
    mf_digest, mf_size = put_blob(mf)
    index['manifests'] = [m for m in index['manifests'] if m.get('annotations', {{}}).get('org.opencontainers.image.ref.name') != tag]
    index['manifests'].append({{'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': mf_digest, 'size': mf_size,
                               'annotations': {{'org.opencontainers.image.ref.name': tag}}}})
    index_path.write_text(json.dumps(index))
    assert args[args.index('--format') + 1] == 'json'
    print(json.dumps({{'digest': mf_digest, 'size': mf_size}}))
elif args[:2] == ['manifest', 'fetch']:
    digest = layout_arg.split('@', 1)[1].split(':', 1)[1]
    sys.stdout.buffer.write((blobs / digest).read_bytes())
else:
    sys.exit(2)
''')
        installed_oras.chmod(0o755)
        self._run_linux_handoff(real_oras=str(installed_oras))
        downstream = [json.loads(line) for line in downstream_log.read_text().splitlines()]
        self.assertEqual([item['argv'][0] for item in downstream], ['push', 'manifest'])
        for item in downstream:
            extra = {int(fd): target for fd, target in item['fd_targets'].items()
                     if int(fd) > 2 and target != '/proc/self/fd'}
            if item['argv'][0] == 'push':
                self.assertEqual(len(extra), 2)
                self.assertTrue(all('memfd:corpus-' in target for target in extra.values()))
            else:
                self.assertEqual(extra, {})


if __name__ == '__main__':
    unittest.main()
