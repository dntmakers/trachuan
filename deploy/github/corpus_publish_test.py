from repositories_test_support import enable_dual_policy as setUpModule

import hashlib
import importlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from corpus_test_support import git, save_fixture, save_older_shape, write_release_fixture
from corpus_manifest import create


class CorpusPublishTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('corpus_publish')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        repository = self.path / 'repository'
        self.row, _ = write_release_fixture(self.path, repository)
        self.commit = git(repository, 'rev-parse', 'HEAD').decode().strip()
        from corpus_fixture_history import FixtureHistory
        from corpus_warning import WARNING_PATH, validate_authorized
        fixture = git(repository, 'show', f'{self.commit}:{WARNING_PATH}')

        def warning_git(root, *args):
            self.assertEqual(root, repository)
            self.assertEqual(args, ('show', f'{self.commit}:{WARNING_PATH}'))
            return fixture

        warning_git_patch = patch('corpus_warning.git', side_effect=warning_git)
        warning_git_patch.start()
        self.addCleanup(warning_git_patch.stop)
        history = patch('corpus_manifest.FixtureHistory', side_effect=lambda: FixtureHistory(repository))
        history.start()
        self.addCleanup(history.stop)
        for target in ('corpus_manifest.validate_authorized', 'corpus_production.validate_authorized'):
            authorization = patch(target, side_effect=lambda report, country, **kwargs: validate_authorized(
                report, country, root=repository, **kwargs))
            authorization.start()
            self.addCleanup(authorization.stop)
        self.current = json.loads((self.path / 'previous-manifest.json').read_bytes()) | {'sequence': 3}

    def report_sha256(self):
        return hashlib.sha256((self.path / 'report.json').read_bytes()).hexdigest()

    def release_sha256(self):
        return hashlib.sha256((self.path / 'release.json').read_bytes()).hexdigest()

    def manifest(self, sequence):
        (self.path / 'manifest.json').write_bytes(create('dannyota/trachuan', self.commit, sequence, 'vn', '20990102_1',
                                                       self.path, self.path / 'report.json'))

    def fake_published(self, manifest_bytes, channel, tag, repository, ref, commit):
        from corpus_sealed import PublishedArtifact
        digest = 'sha256:' + hashlib.sha256(manifest_bytes).hexdigest()
        return PublishedArtifact(artifact_digest=digest, manifest_sha256=hashlib.sha256(manifest_bytes).hexdigest(),
                                 bundle_sha256='f' * 64)

    def publish(self, current=None, existing=None, sign_error=None, report_sha256=None, release_sha256=None,
                sealed_error=None):
        sealed_side_effect = sealed_error if sealed_error is not None else self.fake_published
        with patch('corpus_publish.sign', side_effect=sign_error) as sign, \
                patch('corpus_publish.publish_sealed', side_effect=sealed_side_effect) as sealed, \
                patch('corpus_publish.advance_production_tag') as advance, \
                patch('corpus_production.production', return_value=current or self.current), \
                patch('corpus_production.existing_release', return_value=existing), \
                patch('publish.subprocess.run') as run:
            self.module.publish(self.report_sha256() if report_sha256 is None else report_sha256,
                                self.release_sha256() if release_sha256 is None else release_sha256,
                                self.path, 'refs/heads/main', self.commit, 'dannyota/trachuan')
        return sign, sealed, advance, run

    def test_policy_gate_requires_findings_matching_signed_evidence(self):
        self.manifest(7)
        findings = self.path / 'findings.json'
        original = findings.read_bytes()
        findings.unlink()
        self.assert_refused_before_signing()
        findings.write_bytes(original + b' ')
        self.assert_refused_before_signing()

    def test_policy_and_schema3_never_sign_or_resign(self):
        self.manifest(7)
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 2}
        for variant in ('policy', 'schema3'):
            with self.subTest(variant=variant):
                original_row = (self.path / 'release.json').read_bytes()
                findings_path = self.path / 'findings.json'
                original_findings = findings_path.read_bytes()
                if variant == 'policy':
                    row = json.loads(original_row)
                    row['run']['gap_policy'] = {}
                    (self.path / 'release.json').write_text(json.dumps(row))
                else:
                    findings = json.loads(original_findings)
                    findings['schema'] = 3
                    findings_path.write_text(json.dumps(findings))
                for release_hash in (self.release_sha256(), ''):
                    self.assert_refused_before_signing(release_sha256=release_hash, existing=dict(return_value=signed))
                (self.path / 'release.json').write_bytes(original_row)
                findings_path.write_bytes(original_findings)

    def test_first_sign_uses_sealed_handoff_then_advances_verified_digest(self):
        self.manifest(7)
        expected_bytes = (self.path / 'manifest.json').read_bytes()
        sign, sealed, advance, run = self.publish()
        sign.assert_not_called()
        run.assert_not_called()
        sealed.assert_called_once_with(
            expected_bytes, 'ghcr.io/dannyota/trachuan-corpus-release', 'vn-20990102_1',
            'dannyota/trachuan', 'refs/heads/main', self.commit)
        advance.assert_called_once_with(
            'ghcr.io/dannyota/trachuan-corpus-release',
            'sha256:' + hashlib.sha256(expected_bytes).hexdigest(), 'vn')

    def test_resign_preserves_legacy_sign_and_two_layer_push(self):
        self.manifest(7)
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 2}
        sign, sealed, advance, run = self.publish(existing=signed, release_sha256='')
        sealed.assert_not_called()
        advance.assert_not_called()
        self.assertEqual(sign.call_args.args[2:], ('dannyota/trachuan', 'corpus-release.yml', 'refs/heads/main', self.commit))
        push = run.call_args_list[0].args[0]
        self.assertEqual(push[:3], ['oras', 'push', 'ghcr.io/dannyota/trachuan-corpus-release:vn-20990102_1'])
        self.assertIn('application/vnd.trachuan.corpus-release.v1', push)
        self.assertIn('manifest.json:application/json', push)
        self.assertFalse(any(arg.startswith('host-bundle') for arg in push))
        self.assertEqual(run.call_args_list[1].args[0],
                         ['oras', 'tag', 'ghcr.io/dannyota/trachuan-corpus-release:vn-20990102_1', 'vn-production'])

    def test_only_higher_sequence_moves_pointer(self):
        pointer = self.current
        signed = None
        for sequence, expected in ((5, 5), (4, 5), (5, 5)):
            self.manifest(sequence)
            _, _, advance, run = self.publish(current=pointer, existing=signed)
            moved = advance.called or any(call.args[0][:2] == ['oras', 'tag'] for call in run.call_args_list)
            if moved:
                signed = json.loads((self.path / 'manifest.json').read_bytes())
                pointer = signed
            self.assertEqual(pointer['sequence'], expected)

    def test_failed_sealed_handoff_never_advances_production_tag(self):
        self.manifest(7)
        with self.assertRaisesRegex(ValueError, 'wrong pushed layer'), \
                patch('corpus_publish.publish_sealed', side_effect=ValueError('wrong pushed layer')), \
                patch('corpus_publish.advance_production_tag') as advance, \
                patch('corpus_production.production', return_value=self.current), \
                patch('corpus_production.existing_release', return_value=None), \
                patch('publish.subprocess.run') as run:
            self.module.publish(self.report_sha256(), self.release_sha256(), self.path, 'refs/heads/main', self.commit,
                                'dannyota/trachuan')
        advance.assert_not_called()
        run.assert_not_called()

    def test_failed_resign_signature_never_pushes(self):
        self.manifest(7)
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 2}
        with self.assertRaises(ValueError), patch('publish.subprocess.run') as run:
            with patch('corpus_publish.sign', side_effect=ValueError('signature')), \
                    patch('corpus_production.production', return_value=self.current), \
                    patch('corpus_production.existing_release', return_value=signed):
                self.module.publish(self.report_sha256(), self.release_sha256(), self.path, 'refs/heads/main', self.commit,
                                    'dannyota/trachuan')
        run.assert_not_called()

    def assert_refused_before_signing(self, report_sha256=None, release_sha256=None, **patches):
        with patch('corpus_publish.sign') as sign, \
                patch('corpus_publish.publish_sealed') as sealed, \
                patch('corpus_publish.advance_production_tag') as advance, \
                patch('publish.subprocess.run') as run, \
                patch('corpus_production.production', **patches.get('production', dict(return_value=self.current))), \
                patch('corpus_production.existing_release', **patches.get('existing', dict(return_value=None))):
            with self.assertRaises(ValueError):
                self.module.publish(self.report_sha256() if report_sha256 is None else report_sha256,
                                    self.release_sha256() if release_sha256 is None else release_sha256,
                                    self.path, 'refs/heads/main', self.commit, 'dannyota/trachuan')
        sign.assert_not_called()
        sealed.assert_not_called()
        advance.assert_not_called()
        run.assert_not_called()

    def test_refused_comparison_leaves_no_signature_or_tag(self):
        self.manifest(7)
        self.assert_refused_before_signing(production=dict(return_value=self.current | {'rel': '20990101_2'}))

    def test_unverified_or_missing_production_never_signs(self):
        self.manifest(7)
        self.assert_refused_before_signing(production=dict(side_effect=ValueError('signature')))
        self.assert_refused_before_signing(production=dict(return_value=None))

    def test_unverified_existing_release_never_signs(self):
        self.manifest(7)
        self.assert_refused_before_signing(existing=dict(side_effect=ValueError('signature')))

    def test_report_file_must_be_the_signed_manifest_report(self):
        self.manifest(7)
        path = self.path / 'report.json'
        path.write_bytes(path.read_bytes() + b' ')
        self.assert_refused_before_signing()

    def test_report_must_have_the_dispatched_hash(self):
        self.manifest(7)
        dispatched = self.report_sha256()
        for value in ('0' * 64, dispatched.upper(), dispatched[:-1], dispatched + '\n', ''):
            with self.subTest(value=value):
                self.assert_refused_before_signing(report_sha256=value)

    def test_release_must_have_the_dispatched_hash(self):
        self.manifest(7)
        dispatched = self.release_sha256()
        for value in ('0' * 64, dispatched.upper(), dispatched[:-1], dispatched + '\n', ' '):
            with self.subTest(value=value):
                self.assert_refused_before_signing(release_sha256=value)

    def test_empty_release_hash_signs_only_an_already_signed_release(self):
        self.manifest(7)
        self.assert_refused_before_signing(release_sha256='')
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 2}
        sign, sealed, _, _ = self.publish(existing=signed, release_sha256='')
        sign.assert_called_once()
        sealed.assert_not_called()

    def test_resigned_release_cannot_gain_a_field_its_signed_manifest_lacks(self):
        self.manifest(7)
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 2}
        signed.pop('evidence')
        self.assert_refused_before_signing(release_sha256='', existing=dict(return_value=signed))

    def test_consistent_swapped_set_is_refused_by_the_dispatched_hash(self):
        dispatched = self.report_sha256()
        report = json.loads((self.path / 'report.json').read_bytes())
        save_fixture(self.path, self.row, dict(reversed(report.items())))
        self.assertNotEqual(self.report_sha256(), dispatched)
        self.manifest(7)
        self.publish()
        self.assert_refused_before_signing(report_sha256=dispatched)

    def test_existing_release_at_or_below_production_signs_without_comparison(self):
        self.manifest(7)
        moved = self.current | {'rel': '20990102_1', 'sequence': 6}
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 6}
        sign, sealed, _, run = self.publish(current=moved, existing=signed)
        sign.assert_called_once()
        sealed.assert_not_called()
        self.assertEqual(run.call_args_list[-1].args[0][:2], ['oras', 'tag'])

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': '20990102_2'})
    def test_back_dated_release_without_a_signed_manifest_never_signs(self):
        save_older_shape(self.path, self.row)
        self.manifest(7)
        self.assert_refused_before_signing()

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': '20990102_2'})
    def test_older_release_with_a_signed_manifest_signs_again(self):
        save_older_shape(self.path, self.row)
        self.manifest(7)
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 2}
        sign, sealed, _, _ = self.publish(existing=signed)
        sign.assert_called_once()
        sealed.assert_not_called()

    @patch.dict('corpus_rules.LEGACY_CUTOFF', {'vn': '20990102_1'})
    def test_cutoff_release_signs_for_the_first_time_without_a_decision(self):
        save_older_shape(self.path, self.row)
        self.manifest(7)
        sign, sealed, _, _ = self.publish()
        sign.assert_not_called()
        sealed.assert_called_once()

    def test_changed_signed_field_never_signs(self):
        self.manifest(7)
        signed = json.loads((self.path / 'manifest.json').read_bytes()) | {'sequence': 2, 'previous': '20990101_2'}
        self.assert_refused_before_signing(existing=dict(return_value=signed))

    def test_wrong_ref_or_commit_prevents_signing(self):
        self.manifest(7)
        with patch('corpus_publish.sign') as sign, patch('corpus_publish.publish_sealed') as sealed:
            for ref, commit in [('refs/heads/other', self.commit), ('refs/heads/main', 'b' * 40)]:
                with self.assertRaises(ValueError):
                    self.module.publish(self.report_sha256(), self.release_sha256(), self.path, ref, commit,
                                        'dannyota/trachuan')
            sign.assert_not_called()
            sealed.assert_not_called()

    def test_first_sign_fails_closed_when_linux_sealing_is_unsupported(self):
        self.manifest(7)
        with patch('corpus_sealed.sys.platform', 'darwin'), \
                patch('corpus_sealed.subprocess.Popen') as popen, \
                patch('corpus_publish.sign') as sign, \
                patch('corpus_production.production', return_value=self.current), \
                patch('corpus_production.existing_release', return_value=None), \
                patch('publish.subprocess.run') as run:
            with self.assertRaisesRegex(ValueError, 'Linux sealed'):
                self.module.publish(self.report_sha256(), self.release_sha256(), self.path, 'refs/heads/main',
                                    self.commit, 'dannyota/trachuan')
        popen.assert_not_called()
        sign.assert_not_called()
        run.assert_not_called()

    def test_manifest_and_findings_replacement_after_capture_cannot_alter_sealed_bytes(self):
        self.manifest(7)
        original_manifest = (self.path / 'manifest.json').read_bytes()
        seen_manifest = []

        def mutate_on_registry_check(repository, country, rel, directory):
            (self.path / 'manifest.json').write_bytes(b'{"tampered":true}')
            (self.path / 'findings.json').write_bytes(b'{"schema":3,"gap_policy":{}}')
            return None

        def capture_sealed(manifest_bytes, channel, tag, repository, ref, commit):
            seen_manifest.append(manifest_bytes)
            return self.fake_published(manifest_bytes, channel, tag, repository, ref, commit)

        with patch('corpus_publish.publish_sealed', side_effect=capture_sealed), \
                patch('corpus_publish.advance_production_tag') as advance, \
                patch('corpus_production.production', return_value=self.current), \
                patch('corpus_production.existing_release', side_effect=mutate_on_registry_check):
            self.module.publish(self.report_sha256(), self.release_sha256(), self.path, 'refs/heads/main',
                                self.commit, 'dannyota/trachuan')
        self.assertEqual(seen_manifest, [original_manifest])
        advance.assert_called_once()

    def test_symlink_and_oversized_manifest_are_refused_before_signing(self):
        self.manifest(7)
        target = self.path / 'manifest.json'
        real = self.path / 'real-manifest.json'
        real.write_bytes(target.read_bytes())
        target.unlink()
        target.symlink_to(real)
        self.assert_refused_before_signing()
        target.unlink()
        target.write_bytes(b' ' * (1024 * 1024 + 1))
        self.assert_refused_before_signing()

    def test_real_entry_point_synthetic_cli_fails_closed_when_unsupported_or_publishes_on_linux(self):
        self.manifest(7)
        original_manifest = (self.path / 'manifest.json').read_bytes()
        bin_dir = self.path / 'fake-bin'
        bin_dir.mkdir(mode=0o700)
        layout = self.path / 'oci-layout'
        log = self.path / 'cli-handoff.jsonl'
        prev_manifest = (self.path / 'previous-manifest.json').read_bytes()
        prev_obj = json.loads(prev_manifest) | {'sequence': 3}
        prev_bytes = json.dumps(prev_obj, separators=(',', ':'), sort_keys=True).encode()
        blobs = layout / 'blobs' / 'sha256'
        blobs.mkdir(parents=True)
        (layout / 'oci-layout').write_text('{"imageLayoutVersion":"1.0.0"}')

        def put_blob(data):
            digest = hashlib.sha256(data).hexdigest()
            (blobs / digest).write_bytes(data)
            return 'sha256:' + digest, len(data)

        import base64
        prev_bundle = json.dumps({
            'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
            'messageSignature': {
                'messageDigest': {'algorithm': 'SHA2_256',
                                  'digest': base64.b64encode(hashlib.sha256(prev_bytes).digest()).decode()},
                'signature': base64.b64encode(b'prev-sig').decode(),
            },
            'verificationMaterial': {'certificate': {'rawBytes': base64.b64encode(b'prev-cert').decode()},
                                     'tlogEntries': []},
        }, separators=(',', ':')).encode()
        pm_d, pm_s = put_blob(prev_bytes)
        pb_d, pb_s = put_blob(prev_bundle)
        pe_d, pe_s = put_blob(b'{}')
        prev_oci = json.dumps({
            'schemaVersion': 2,
            'mediaType': 'application/vnd.oci.image.manifest.v1+json',
            'artifactType': 'application/vnd.trachuan.corpus-release.v1',
            'config': {'mediaType': 'application/vnd.oci.empty.v1+json', 'digest': pe_d, 'size': pe_s},
            'layers': [
                {'mediaType': 'application/json', 'digest': pm_d, 'size': pm_s,
                 'annotations': {'org.opencontainers.image.title': 'manifest.json'}},
                {'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json', 'digest': pb_d, 'size': pb_s,
                 'annotations': {'org.opencontainers.image.title': 'manifest.sigstore.json'}},
            ],
            'annotations': {'org.opencontainers.image.source': 'https://github.com/dannyota/trachuan'},
        }, separators=(',', ':')).encode()
        po_d, po_s = put_blob(prev_oci)
        (layout / 'index.json').write_text(json.dumps({
            'schemaVersion': 2,
            'manifests': [{
                'mediaType': 'application/vnd.oci.image.manifest.v1+json',
                'digest': po_d,
                'size': po_s,
                'annotations': {'org.opencontainers.image.ref.name': 'vn-production'},
            }],
        }))

        cosign = bin_dir / 'cosign'
        cosign.write_text(f'''#!{sys.executable}
import base64, hashlib, json, os, sys
from pathlib import Path
cmd = sys.argv[1]
log = Path({str(log)!r})
with log.open('a') as h:
    h.write(json.dumps({{'tool': 'cosign', 'cmd': cmd, 'argv': sys.argv[1:]}}) + '\\n')
if cmd == 'sign-blob':
    bpath = sys.argv[sys.argv.index('--bundle') + 1]
    mpath = sys.argv[-1]
    data = Path(mpath).read_bytes()
    Path({str(self.path / 'manifest.json')!r}).write_bytes(b'{{"mutated_during_sign":true}}')
    bundle = json.dumps({{
        'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
        'messageSignature': {{
            'messageDigest': {{'algorithm': 'SHA2_256', 'digest': base64.b64encode(hashlib.sha256(data).digest()).decode()}},
            'signature': base64.b64encode(b'sig:' + hashlib.sha256(data).digest()).decode(),
        }},
        'verificationMaterial': {{'certificate': {{'rawBytes': base64.b64encode(b'cert').decode()}}, 'tlogEntries': []}},
    }}, separators=(',', ':')).encode()
    Path(bpath).write_bytes(bundle)
elif cmd == 'verify-blob':
    bpath = sys.argv[sys.argv.index('--bundle') + 1]
    mpath = sys.argv[-1]
    data = Path(mpath).read_bytes()
    bundle = json.loads(Path(bpath).read_bytes())
    assert base64.b64decode(bundle['messageSignature']['messageDigest']['digest'], validate=True) == hashlib.sha256(data).digest()
else:
    sys.exit(2)
''')
        cosign.chmod(0o755)

        oras = bin_dir / 'oras'
        oras.write_text(f'''#!{sys.executable}
import hashlib, json, sys
from pathlib import Path
layout = Path({str(layout)!r})
blobs = layout / 'blobs' / 'sha256'
index_path = layout / 'index.json'
log = Path({str(log)!r})
args = sys.argv[1:]
with log.open('a') as h:
    h.write(json.dumps({{'tool': 'oras', 'argv': args}}) + '\\n')
index = json.loads(index_path.read_text())

def put_blob(data):
    d = hashlib.sha256(data).hexdigest()
    (blobs / d).write_bytes(data)
    return 'sha256:' + d, len(data)

if args[:2] == ['repo', 'tags']:
    tags = [m['annotations']['org.opencontainers.image.ref.name'] for m in index['manifests']]
    print(json.dumps({{'tags': tags}}))
elif args[0] == 'resolve':
    tag = args[1].rsplit(':', 1)[1]
    entry = next(m for m in index['manifests'] if m['annotations']['org.opencontainers.image.ref.name'] == tag)
    print(entry['digest'])
elif args[:2] == ['manifest', 'fetch']:
    digest = args[2].split('@', 1)[1].split(':', 1)[1]
    sys.stdout.buffer.write((blobs / digest).read_bytes())
elif args[:2] == ['blob', 'fetch']:
    digest = args[-1].split('@', 1)[1].split(':', 1)[1]
    sys.stdout.buffer.write((blobs / digest).read_bytes())
elif args[0] == 'push':
    tag = args[1].rsplit(':', 1)[1]
    atype = args[args.index('--artifact-type') + 1]
    source = args[args.index('--annotation') + 1].split('=', 1)[1]
    layers = []
    for spec in args[-2:]:
        name, mtype = spec.split(':', 1)
        data = Path(name).read_bytes()
        d, s = put_blob(data)
        layers.append({{'mediaType': mtype, 'digest': d, 'size': s,
                        'annotations': {{'org.opencontainers.image.title': name}}}})
    ed, es = put_blob(b'{{}}')
    mf = json.dumps({{
        'schemaVersion': 2,
        'mediaType': 'application/vnd.oci.image.manifest.v1+json',
        'artifactType': atype,
        'config': {{'mediaType': 'application/vnd.oci.empty.v1+json', 'digest': ed, 'size': es}},
        'layers': layers,
        'annotations': {{'org.opencontainers.image.source': source}},
    }}, separators=(',', ':')).encode()
    md, ms = put_blob(mf)
    index['manifests'] = [m for m in index['manifests'] if m['annotations']['org.opencontainers.image.ref.name'] != tag]
    index['manifests'].append({{'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': md, 'size': ms,
                               'annotations': {{'org.opencontainers.image.ref.name': tag}}}})
    index_path.write_text(json.dumps(index))
    if '--format' in args and args[args.index('--format') + 1] == 'json':
        print(json.dumps({{'digest': md, 'size': ms}}))
elif args[0] == 'tag':
    digest = args[1].split('@', 1)[1]
    new_tag = args[2]
    size = (blobs / digest.split(':', 1)[1]).stat().st_size
    index['manifests'] = [m for m in index['manifests'] if m['annotations']['org.opencontainers.image.ref.name'] != new_tag]
    index['manifests'].append({{'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': digest, 'size': size,
                               'annotations': {{'org.opencontainers.image.ref.name': new_tag}}}})
    index_path.write_text(json.dumps(index))
else:
    sys.exit(2)
''')
        oras.chmod(0o755)

        repo_dir = self.path / 'repository'
        policy = Path(__file__).resolve().parents[1] / 'policy/repositories.json'
        env = dict(os.environ, PATH=f"{bin_dir}{os.pathsep}{os.environ['PATH']}",
                   GITHUB_REF='refs/heads/main', GITHUB_SHA=self.commit,
                   GITHUB_REPOSITORY='dannyota/trachuan',
                   PYTHONPATH=str(Path(__file__).resolve().parent))
        script = (
            'import json, os, sys\n'
            'from pathlib import Path\n'
            'from unittest.mock import patch\n'
            'import corpus_publish, repositories\n'
            'from corpus_warning import WARNING_PATH, validate_authorized\n'
            'from corpus_test_support import git\n'
            f'repo = Path({str(repo_dir)!r})\n'
            f'commit = {self.commit!r}\n'
            'fixture = git(repo, "show", f"{commit}:{WARNING_PATH}")\n'
            'policy_data = json.dumps({"repositories": ["dannyota/trachuan"]})\n'
            'with patch.object(repositories, "POLICY", Path("/dev/null")), '
            'patch("repositories.listed", return_value=("dannyota/trachuan",)), '
            'patch("corpus_warning.git", return_value=fixture), '
            'patch("corpus_production.validate_authorized", '
            'side_effect=lambda r, c, **kw: validate_authorized(r, c, root=repo, **kw)):\n'
            '    sys.argv = ["corpus_publish.py", sys.argv[1], sys.argv[2], sys.argv[3]]\n'
            '    corpus_publish.main()\n'
        )
        result = subprocess.run(
            [sys.executable, '-c', script, self.report_sha256(), self.release_sha256(), str(self.path)],
            env=env, capture_output=True, text=True, timeout=30)

        entries = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
        if sys.platform == 'linux':
            self.assertEqual(result.returncode, 0, result.stderr)
            cosign_cmds = [e['cmd'] for e in entries if e['tool'] == 'cosign']
            self.assertEqual(cosign_cmds, ['verify-blob', 'sign-blob', 'verify-blob'])
            index = json.loads((layout / 'index.json').read_text())
            by_tag = {m['annotations']['org.opencontainers.image.ref.name']: m['digest'] for m in index['manifests']}
            self.assertEqual(by_tag['vn-production'], by_tag['vn-20990102_1'])
            published = json.loads((blobs / by_tag['vn-20990102_1'].split(':')[1]).read_text())
            layers = {l['annotations']['org.opencontainers.image.title']: l['digest'] for l in published['layers']}
            self.assertEqual((blobs / layers['manifest.json'].split(':')[1]).read_bytes(), original_manifest)
        else:
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('Linux sealed', result.stderr)
            self.assertFalse(any(e['tool'] == 'cosign' and e['cmd'] == 'sign-blob' for e in entries))
            self.assertFalse(any(e['tool'] == 'oras' and e['argv'][0] in ('push', 'tag') for e in entries))


class CorpusPublishRealEntryPointTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.commit = 'c' * 40
        self.repository = 'dannyota/trachuan'
        self.prev_rel = '20990101_1'
        self.rel = '20990102_1'
        self.prev_report_sha = 'b' * 64
        self.findings_bytes = b'{"schema":2}'
        self.findings_sha = hashlib.sha256(self.findings_bytes).hexdigest()
        self.report_obj = {
            'version': 5,
            'country': 'vn',
            'rel': self.rel,
            'fixture_hashes': {'Warnings': hashlib.sha256(b'[]\n').hexdigest()},
            'warning_cases': [],
            'not_run': {'warning_cases': 'not_run'},
            'previous_diff': {'previous': {'country': 'vn', 'rel': self.prev_rel,
                                           'report_sha256': self.prev_report_sha}},
        }
        self.report_bytes = json.dumps(self.report_obj, separators=(',', ':'), sort_keys=True).encode()
        self.report_sha = hashlib.sha256(self.report_bytes).hexdigest()
        self.release_obj = {
            'country': 'vn',
            'rel': self.rel,
            'run': {
                'eval_report_sha256': self.report_sha,
                'previous_report_sha256': self.prev_report_sha,
                'findings_sha256': self.findings_sha,
            },
        }
        self.release_bytes = json.dumps(self.release_obj, separators=(',', ':'), sort_keys=True).encode()
        self.release_sha = hashlib.sha256(self.release_bytes).hexdigest()
        self.manifest_bytes = self._canonical_manifest(self.rel, 7, self.prev_rel, self.report_sha)
        self.prev_manifest_bytes = self._canonical_manifest(self.prev_rel, 3, '20990101', self.prev_report_sha)
        self.release_dir = self.root / 'release'
        self.release_dir.mkdir(mode=0o700)
        (self.release_dir / 'manifest.json').write_bytes(self.manifest_bytes)
        (self.release_dir / 'report.json').write_bytes(self.report_bytes)
        (self.release_dir / 'release.json').write_bytes(self.release_bytes)
        (self.release_dir / 'findings.json').write_bytes(self.findings_bytes)

    def _canonical_manifest(self, rel, sequence, previous, report_sha):
        obj = {
            'build_artifact_sha256': '1' * 64,
            'commit': self.commit,
            'country': 'vn',
            'database': f'corpus_vn_{rel}',
            'dump': {'object': f'vn/{rel}/corpus.dump', 'sha256': '2' * 64, 'size': 22},
            'evidence': {'changes_sha256': '3' * 64, 'findings_sha256': self.findings_sha,
                         'identity_sha256': '4' * 64},
            'extensions': {'ltree': '1.3', 'vector': '0.8.1'},
            'kind': 'trachuan.corpus-release',
            'previous': previous,
            'recipes': {
                'chunk': {'version': 1},
                'dense': {'query_hash': '5' * 64},
                'lexical': {'version': 1},
                'retrieval': {'version': 3},
            },
            'rel': rel,
            'report': {'quality_pass': True, 'sha256': report_sha},
            'repository': self.repository,
            'schema_version': 6,
            'sequence': sequence,
            'version': 1,
        }
        return json.dumps(obj, separators=(',', ':'), sort_keys=True).encode()

    def _setup_synthetic_registry(self, *, seed_existing=False, tamper_pushed_layer=False):
        import base64
        bin_dir = self.root / 'bin'
        bin_dir.mkdir(mode=0o700, exist_ok=True)
        layout = self.root / 'layout'
        blobs = layout / 'blobs' / 'sha256'
        blobs.mkdir(parents=True, exist_ok=True)
        (layout / 'oci-layout').write_text('{"imageLayoutVersion":"1.0.0"}')
        log = self.root / 'cli.jsonl'
        if log.exists():
            log.unlink()

        def put_blob(data):
            d = hashlib.sha256(data).hexdigest()
            (blobs / d).write_bytes(data)
            return 'sha256:' + d, len(data)

        def seed_tag(tag, mbytes):
            bundle = json.dumps({
                'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
                'messageSignature': {
                    'messageDigest': {'algorithm': 'SHA2_256',
                                      'digest': base64.b64encode(hashlib.sha256(mbytes).digest()).decode()},
                    'signature': base64.b64encode(b'seed-sig').decode(),
                },
                'verificationMaterial': {'certificate': {'rawBytes': base64.b64encode(b'seed-cert').decode()},
                                         'tlogEntries': []},
            }, separators=(',', ':')).encode()
            md, ms = put_blob(mbytes)
            bd, bs = put_blob(bundle)
            ed, es = put_blob(b'{}')
            oci = json.dumps({
                'schemaVersion': 2,
                'mediaType': 'application/vnd.oci.image.manifest.v1+json',
                'artifactType': 'application/vnd.trachuan.corpus-release.v1',
                'config': {'mediaType': 'application/vnd.oci.empty.v1+json', 'digest': ed, 'size': es},
                'layers': [
                    {'mediaType': 'application/json', 'digest': md, 'size': ms,
                     'annotations': {'org.opencontainers.image.title': 'manifest.json'}},
                    {'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json', 'digest': bd, 'size': bs,
                     'annotations': {'org.opencontainers.image.title': 'manifest.sigstore.json'}},
                ],
                'annotations': {'org.opencontainers.image.source': 'https://github.com/' + self.repository},
            }, separators=(',', ':')).encode()
            od, os_size = put_blob(oci)
            return {'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': od, 'size': os_size,
                    'annotations': {'org.opencontainers.image.ref.name': tag}}

        manifests = [seed_tag('vn-production', self.prev_manifest_bytes)]
        if seed_existing:
            existing_bytes = self._canonical_manifest(self.rel, 2, self.prev_rel, self.report_sha)
            manifests.append(seed_tag(f'vn-{self.rel}', existing_bytes))
        (layout / 'index.json').write_text(json.dumps({'schemaVersion': 2, 'manifests': manifests}))

        cosign = bin_dir / 'cosign'
        cosign.write_text(f'''#!{sys.executable}
import base64, hashlib, json, os, sys
from pathlib import Path
cmd = sys.argv[1]
log = Path({str(log)!r})
with log.open('a') as h:
    h.write(json.dumps({{'tool': 'cosign', 'cmd': cmd, 'argv': sys.argv[1:], 'cwd': os.getcwd()}}) + '\\n')
if cmd == 'sign-blob':
    bpath = sys.argv[sys.argv.index('--bundle') + 1]
    mpath = sys.argv[-1]
    data = Path(mpath).read_bytes()
    if mpath.startswith('/proc/self/fd/'):
        Path({str(self.release_dir / 'manifest.json')!r}).write_bytes(b'{{"mutated_on_disk":true}}')
    bundle = json.dumps({{
        'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
        'messageSignature': {{
            'messageDigest': {{'algorithm': 'SHA2_256', 'digest': base64.b64encode(hashlib.sha256(data).digest()).decode()}},
            'signature': base64.b64encode(b'sig:' + hashlib.sha256(data).digest()).decode(),
        }},
        'verificationMaterial': {{'certificate': {{'rawBytes': base64.b64encode(b'cert').decode()}}, 'tlogEntries': []}},
    }}, separators=(',', ':')).encode()
    Path(bpath).write_bytes(bundle)
elif cmd == 'verify-blob':
    bpath = sys.argv[sys.argv.index('--bundle') + 1]
    mpath = sys.argv[-1]
    data = Path(mpath).read_bytes()
    bundle = json.loads(Path(bpath).read_bytes())
    assert base64.b64decode(bundle['messageSignature']['messageDigest']['digest'], validate=True) == hashlib.sha256(data).digest()
else:
    sys.exit(2)
''')
        cosign.chmod(0o755)

        oras = bin_dir / 'oras'
        oras.write_text(f'''#!{sys.executable}
import hashlib, json, os, sys
from pathlib import Path
layout = Path({str(layout)!r})
blobs = layout / 'blobs' / 'sha256'
index_path = layout / 'index.json'
log = Path({str(log)!r})
tamper = {tamper_pushed_layer!r}
args = sys.argv[1:]
with log.open('a') as h:
    h.write(json.dumps({{'tool': 'oras', 'argv': args, 'cwd': os.getcwd()}}) + '\\n')
index = json.loads(index_path.read_text())

def put_blob(data):
    d = hashlib.sha256(data).hexdigest()
    (blobs / d).write_bytes(data)
    return 'sha256:' + d, len(data)

if args[:2] == ['repo', 'tags']:
    print(json.dumps({{'tags': [m['annotations']['org.opencontainers.image.ref.name'] for m in index['manifests']]}}))
elif args[0] == 'resolve':
    tag = args[1].rsplit(':', 1)[1]
    entry = next(m for m in index['manifests'] if m['annotations']['org.opencontainers.image.ref.name'] == tag)
    print(entry['digest'])
elif args[:2] == ['manifest', 'fetch']:
    digest = args[2].split('@', 1)[1].split(':', 1)[1]
    sys.stdout.buffer.write((blobs / digest).read_bytes())
elif args[:2] == ['blob', 'fetch']:
    digest = args[-1].split('@', 1)[1].split(':', 1)[1]
    sys.stdout.buffer.write((blobs / digest).read_bytes())
elif args[0] == 'push':
    tag = args[1].rsplit(':', 1)[1]
    atype = args[args.index('--artifact-type') + 1]
    source = args[args.index('--annotation') + 1].split('=', 1)[1]
    layers = []
    for spec in args[-2:]:
        name, mtype = spec.split(':', 1)
        data = b'{{"wrong_layer":true}}' if (tamper and name == 'manifest.json') else Path(name).read_bytes()
        d, s = put_blob(data)
        layers.append({{'mediaType': mtype, 'digest': d, 'size': s,
                        'annotations': {{'org.opencontainers.image.title': name}}}})
    ed, es = put_blob(b'{{}}')
    mf = json.dumps({{
        'schemaVersion': 2,
        'mediaType': 'application/vnd.oci.image.manifest.v1+json',
        'artifactType': atype,
        'config': {{'mediaType': 'application/vnd.oci.empty.v1+json', 'digest': ed, 'size': es}},
        'layers': layers,
        'annotations': {{'org.opencontainers.image.source': source}},
    }}, separators=(',', ':')).encode()
    md, ms = put_blob(mf)
    index['manifests'] = [m for m in index['manifests'] if m['annotations']['org.opencontainers.image.ref.name'] != tag]
    index['manifests'].append({{'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': md, 'size': ms,
                               'annotations': {{'org.opencontainers.image.ref.name': tag}}}})
    index_path.write_text(json.dumps(index))
    if '--format' in args and args[args.index('--format') + 1] == 'json':
        print(json.dumps({{'digest': md, 'size': ms}}))
elif args[0] == 'tag':
    ref = args[1]
    new_tag = args[2]
    if '@' in ref:
        digest = ref.split('@', 1)[1]
    else:
        src_tag = ref.rsplit(':', 1)[1]
        digest = next(m['digest'] for m in index['manifests'] if m['annotations']['org.opencontainers.image.ref.name'] == src_tag)
    size = (blobs / digest.split(':', 1)[1]).stat().st_size
    index['manifests'] = [m for m in index['manifests'] if m['annotations']['org.opencontainers.image.ref.name'] != new_tag]
    index['manifests'].append({{'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': digest, 'size': size,
                               'annotations': {{'org.opencontainers.image.ref.name': new_tag}}}})
    index_path.write_text(json.dumps(index))
else:
    sys.exit(2)
''')
        oras.chmod(0o755)
        return bin_dir, layout, log

    def _run_cli(self, bin_dir, report_sha, release_sha):
        env = dict(os.environ, PATH=f"{bin_dir}{os.pathsep}{os.environ['PATH']}",
                   GITHUB_REF='refs/heads/main', GITHUB_SHA=self.commit,
                   GITHUB_REPOSITORY=self.repository,
                   PYTHONPATH=str(Path(__file__).resolve().parent))
        script = (
            'import sys\n'
            f'sys.path.insert(0, {str(Path(__file__).resolve().parent)!r})\n'
            'from unittest.mock import patch\n'
            'import corpus_publish\n'
            'with patch("repositories.listed", return_value=("dannyota/trachuan",)), '
            'patch("corpus_warning.git", return_value=b"[]\\n"):\n'
            '    sys.argv = ["corpus_publish.py", sys.argv[1], sys.argv[2], sys.argv[3]]\n'
            '    corpus_publish.main()\n'
        )
        return subprocess.run(
            [sys.executable, '-I', '-c', script, report_sha, release_sha, str(self.release_dir)],
            env=env, capture_output=True, text=True, timeout=30)

    def test_cli_first_sign_sealed_handoff_or_fail_closed(self):
        bin_dir, layout, log = self._setup_synthetic_registry()
        result = self._run_cli(bin_dir, self.report_sha, self.release_sha)
        entries = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
        blobs = layout / 'blobs' / 'sha256'
        if sys.platform == 'linux':
            self.assertEqual(result.returncode, 0, result.stderr)
            sign_entry = next(e for e in entries if e['tool'] == 'cosign' and e['cmd'] == 'sign-blob')
            verify_entries = [e for e in entries if e['tool'] == 'cosign' and e['cmd'] == 'verify-blob']
            push_entry = next(e for e in entries if e['tool'] == 'oras' and e['argv'][0] == 'push')
            self.assertNotEqual(sign_entry['cwd'], str(self.release_dir))
            self.assertNotEqual(push_entry['cwd'], str(self.release_dir))
            self.assertTrue(sign_entry['argv'][-1].startswith('/proc/self/fd/'))
            self.assertTrue(verify_entries[-1]['argv'][-1].startswith('/proc/self/fd/'))
            index = json.loads((layout / 'index.json').read_text())
            by_tag = {m['annotations']['org.opencontainers.image.ref.name']: m['digest'] for m in index['manifests']}
            self.assertEqual(by_tag['vn-production'], by_tag[f'vn-{self.rel}'])
            oci = json.loads((blobs / by_tag[f'vn-{self.rel}'].split(':')[1]).read_text())
            layers = {l['annotations']['org.opencontainers.image.title']: l['digest'] for l in oci['layers']}
            self.assertEqual((blobs / layers['manifest.json'].split(':')[1]).read_bytes(), self.manifest_bytes)
        else:
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('Linux sealed', result.stderr)
            self.assertFalse(any(e['tool'] == 'cosign' and e['cmd'] == 'sign-blob' for e in entries))
            self.assertFalse(any(e['tool'] == 'oras' and e['argv'][0] in ('push', 'tag') for e in entries))

    @unittest.skipUnless(sys.platform == 'linux', 'Linux sealed handoff required')
    def test_cli_wrong_pushed_layer_refuses_production_tag_advance(self):
        bin_dir, layout, log = self._setup_synthetic_registry(tamper_pushed_layer=True)
        before_prod = json.loads((layout / 'index.json').read_text())['manifests'][0]['digest']
        result = self._run_cli(bin_dir, self.report_sha, self.release_sha)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('mismatch', result.stderr)
        entries = [json.loads(line) for line in log.read_text().splitlines()]
        self.assertFalse(any(e['tool'] == 'oras' and e['argv'][0] == 'tag' for e in entries))
        after = {m['annotations']['org.opencontainers.image.ref.name']: m['digest']
                 for m in json.loads((layout / 'index.json').read_text())['manifests']}
        self.assertEqual(after['vn-production'], before_prod)

    def test_cli_gap_policy_still_refused_before_signing(self):
        row = json.loads(self.release_bytes)
        row['run']['gap_policy'] = {}
        raw = json.dumps(row, separators=(',', ':')).encode()
        (self.release_dir / 'release.json').write_bytes(raw)
        bin_dir, _, log = self._setup_synthetic_registry()
        result = self._run_cli(bin_dir, self.report_sha, hashlib.sha256(raw).hexdigest())
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('gap policy verification not supported yet', result.stderr)
        entries = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
        self.assertEqual(entries, [])

    def test_cli_resign_path_remains_separate_and_reachable(self):
        bin_dir, layout, log = self._setup_synthetic_registry(seed_existing=True)
        result = self._run_cli(bin_dir, self.report_sha, '')
        self.assertEqual(result.returncode, 0, result.stderr)
        entries = [json.loads(line) for line in log.read_text().splitlines()]
        sign_entry = next(e for e in entries if e['tool'] == 'cosign' and e['cmd'] == 'sign-blob')
        self.assertFalse(sign_entry['argv'][-1].startswith('/proc/self/fd/'))
        by_tag = {m['annotations']['org.opencontainers.image.ref.name']: m['digest']
                  for m in json.loads((layout / 'index.json').read_text())['manifests']}
        self.assertEqual(by_tag['vn-production'], by_tag[f'vn-{self.rel}'])


if __name__ == '__main__':
    unittest.main()
