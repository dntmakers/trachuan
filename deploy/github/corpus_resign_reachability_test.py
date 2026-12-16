import base64
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
REPOSITORY = 'dannyota/trachuan'
CHANNEL = 'ghcr.io/dannyota/trachuan-corpus-release'
EXEMPT = {'commit', 'sequence', 'heading_review'}
TRAPPED = ('report_numbers', 'artifact_snapshot', 'corpus_manifest', 'corpus_previous', 'corpus_storage', 'object_store', 'corpus_fixture_history',
           'corpus_warning', 'corpus_comparison', 'corpus_revision', 'corpus_revision_support', 'corpus_period',
           'corpus_floors', 'corpus_old_product', 'corpus_report_contract', 'corpus_cohorts', 'corpus_rules',
           'corpus_build_schema', 'corpus_evidence', 'corpus_gap_policy', 'corpus_gap_observation',
           'corpus_gap_coverage', 'corpus_gap_review', 'corpus_gap_wire', 'gap_profile', 'corpus_production',
           'corpus_publish', 'corpus_upload', 'corpus_dump', 'corpus_verified', 'frameworks_dump')
FINDINGS = {'20990101_1': b'{"schema":2}', '20990102_1': b'{"schema":3,"gap_policy":{"knowledge_stale":"observe"}}'}

COSIGN = '''#!{python}
import base64, hashlib, json, sys
from pathlib import Path
with open({log!r}, 'a') as log:
    log.write(json.dumps({{'tool': 'cosign', 'argv': sys.argv[1:]}}) + '\\n')
bundle_path, manifest = sys.argv[sys.argv.index('--bundle') + 1], Path(sys.argv[-1]).read_bytes()
digest = base64.b64encode(hashlib.sha256(manifest).digest()).decode()
if sys.argv[1] == 'sign-blob':
    Path(bundle_path).write_text(json.dumps({{
        'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
        'messageSignature': {{'messageDigest': {{'algorithm': 'SHA2_256', 'digest': digest}}, 'signature': 'c2ln'}},
        'verificationMaterial': {{'certificate': {{'rawBytes': 'Y2VydA=='}}, 'tlogEntries': []}}}}))
elif sys.argv[1] != 'verify-blob' or json.loads(Path(bundle_path).read_bytes())['messageSignature']['messageDigest']['digest'] != digest:
    sys.exit(1)
'''

ORAS = '''#!{python}
import hashlib, json, os, sys
from pathlib import Path
blobs, index_path, args = Path({blobs!r}), Path({index!r}), sys.argv[1:]
with open({log!r}, 'a') as log:
    log.write(json.dumps({{'tool': 'oras', 'argv': args}}) + '\\n')
index = json.loads(index_path.read_text())
def put(data):
    digest = hashlib.sha256(data).hexdigest()
    (blobs / digest).write_bytes(data)
    return 'sha256:' + digest, len(data)
def retag(tag, digest, size):
    index[:] = [entry for entry in index if entry['tag'] != tag] + [dict(tag=tag, digest=digest, size=size)]
    index_path.write_text(json.dumps(index))
def by_tag(reference):
    if '@' in reference:
        digest = reference.split('@', 1)[1]
        return dict(digest=digest, size=(blobs / digest.split(':', 1)[1]).stat().st_size)
    return next(entry for entry in index if entry['tag'] == reference.rsplit(':', 1)[1])
tamper = os.environ.get('FAKE_TAMPER', '')
if args[:2] == ['repo', 'tags']:
    print(json.dumps({{'tags': [entry['tag'] for entry in index]}}))
elif args[0] == 'resolve':
    print(by_tag(args[1])['digest'])
elif args[:2] in (['manifest', 'fetch'], ['blob', 'fetch']):
    sys.stdout.buffer.write((blobs / args[-1].split('@sha256:', 1)[1]).read_bytes())
elif args[0] == 'push':
    layers = []
    for spec in args[-2:]:
        name, media = spec.split(':', 1)
        data = b'{{"wrong":true}}' if tamper == 'layer' and name == 'manifest.json' else Path(name).read_bytes()
        digest, size = put(data)
        layers.append({{'mediaType': media, 'digest': digest, 'size': size,
                        'annotations': {{'org.opencontainers.image.title': name}}}})
    tag = args[1].rsplit(':', 1)[1]
    digest, size = put(json.dumps({{
        'schemaVersion': 2, 'artifactType': args[args.index('--artifact-type') + 1], 'layers': layers,
        'annotations': {{'org.opencontainers.image.source': args[args.index('--annotation') + 1].split('=', 1)[1]}}}}).encode())
    retag(tag, digest, size)
    if tamper == 'move':
        moved = by_tag('x:vn-production')
        retag(tag, moved['digest'], moved['size'])
    if '--format' in args:
        print(json.dumps({{'digest': digest, 'size': size}}))
elif args[0] == 'tag':
    entry = by_tag(args[1])
    retag(args[2], entry['digest'], entry['size'])
else:
    sys.exit(2)
'''

SCRIPT = '''
import importlib.abc, sys
sys.path.insert(0, {here!r})
class Trap(importlib.abc.MetaPathFinder):
    def find_spec(self, name, path, target=None):
        if name in {trapped!r}:
            raise ImportError('re-sign reached ' + name)
sys.meta_path.insert(0, Trap())
from unittest.mock import patch
with patch('repositories.listed', return_value=({repository!r},)):
    import corpus_pin, corpus_resign
    country, rel, report, directory = sys.argv[1:]
    sys.argv = ['corpus_pin.py', country, rel, '', directory]
    corpus_pin.main()
    sys.argv = ['corpus_resign.py', country, rel, report, directory]
    corpus_resign.main()
'''


def manifest(rel, sequence, schema, previous):
    obj = dict(kind='trachuan.corpus-release', version=1, repository=REPOSITORY, commit='a' * 40, country='vn', rel=rel,
               database='corpus_vn_' + rel, sequence=sequence, previous=previous,
               dump=dict(object=f'vn/{rel}/corpus.dump', sha256='1' * 64, size=22),
               report=dict(sha256=hashlib.sha256(rel.encode()).hexdigest(), quality_pass=True),
               build_artifact_sha256='2' * 64, schema_version=schema, extensions=dict(vector='0.8.1', ltree='1.3'),
               recipes=dict(dense=dict(query_hash='3' * 64), chunk=dict(version=1), lexical=dict(version=1),
                            retrieval=dict(version=3)),
               heading_evidence=dict(projection=1, scan_sha256='4' * 64, exclusions_sha256='5' * 64),
               heading_review=dict(projection=1, scan_sha256='4' * 64, exclusions_sha256='5' * 64,
                                   reviewer='coordinator', date='2099-01-02'))
    if rel in FINDINGS:
        obj['evidence'] = dict(findings_sha256=hashlib.sha256(FINDINGS[rel]).hexdigest(), identity_sha256='6' * 64,
                               changes_sha256='7' * 64)
    if schema == 9:
        obj['changes_projection'] = dict(version=2, sha256='8' * 64)
    return obj


def canonical(obj):
    return json.dumps(obj, ensure_ascii=False, separators=(',', ':'), sort_keys=True).encode()


class ResignReachabilityTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.blobs = self.root / 'blobs'
        self.blobs.mkdir()
        self.index = self.root / 'index.json'
        self.log = self.root / 'calls.jsonl'
        self.bin = self.root / 'bin'
        self.bin.mkdir()
        tools = dict(blobs=str(self.blobs), index=str(self.index), log=str(self.log), python=sys.executable)
        for name, text in (('cosign', COSIGN), ('oras', ORAS),
                           ('aws', "#!{python}\nimport sys\nopen({log!r}, 'a').write('aws\\n')\nsys.exit(1)\n")):
            (self.bin / name).write_text(text.format(**tools))
            (self.bin / name).chmod(0o755)
        self.signed = {'20990101_1': manifest('20990101_1', 5, 8, '20981231_1'),
                       '20990102_1': manifest('20990102_1', 7, 9, '20990101_1'),
                       '20990103_1': manifest('20990103_1', 9, 8, '20990102_1')}
        entries = []
        for rel, obj in self.signed.items():
            entries.append(dict(tag='vn-' + rel) | self.seed(canonical(obj)))
        entries.append(dict(entries[-1], tag='vn-production'))
        self.index.write_text(json.dumps(entries))

    def seed(self, data):
        digest = base64.b64encode(hashlib.sha256(data).digest()).decode()
        bundle = json.dumps({'mediaType': 'application/vnd.dev.sigstore.bundle.v0.3+json',
                             'messageSignature': {'messageDigest': {'algorithm': 'SHA2_256', 'digest': digest},
                                                  'signature': 'c2ln'},
                             'verificationMaterial': {'certificate': {'rawBytes': 'Y2VydA=='}, 'tlogEntries': []}}).encode()
        layers = []
        for name, media, blob in (('manifest.json', 'application/json', data),
                                  ('manifest.sigstore.json', 'application/vnd.dev.sigstore.bundle.v0.3+json', bundle)):
            layers.append({'mediaType': media, 'digest': self.put(blob), 'size': len(blob),
                           'annotations': {'org.opencontainers.image.title': name}})
        oci = json.dumps({'schemaVersion': 2, 'artifactType': 'application/vnd.trachuan.corpus-release.v1',
                          'layers': layers}).encode()
        return dict(digest=self.put(oci), size=len(oci))

    def put(self, data):
        digest = hashlib.sha256(data).hexdigest()
        (self.blobs / digest).write_bytes(data)
        return 'sha256:' + digest

    def tags(self):
        return {entry['tag']: entry['digest'] for entry in json.loads(self.index.read_text())}

    def manifest_at(self, tag):
        oci = json.loads((self.blobs / self.tags()[tag].split(':', 1)[1]).read_bytes())
        layer = next(item for item in oci['layers'] if item['annotations']['org.opencontainers.image.title'] == 'manifest.json')
        return json.loads((self.blobs / layer['digest'].split(':', 1)[1]).read_bytes())

    def resign(self, rel, run_number, report=None, tamper=''):
        env = dict(PATH=f'{self.bin}{os.pathsep}/usr/bin{os.pathsep}/bin', HOME=str(self.root), GITHUB_REF='refs/heads/main',
                   GITHUB_SHA='c' * 40, GITHUB_REPOSITORY=REPOSITORY, GITHUB_RUN_NUMBER=str(run_number), FAKE_TAMPER=tamper)
        script = SCRIPT.format(here=str(HERE), trapped=TRAPPED, repository=REPOSITORY)
        release_dir = self.root / f'release-{run_number}'
        return subprocess.run([sys.executable, '-I', '-c', script, 'vn', rel,
                               report or self.signed[rel]['report']['sha256'], str(release_dir)],
                              env=env, capture_output=True, text=True, timeout=60, cwd=self.root)

    def calls(self):
        return self.log.read_text().splitlines() if self.log.exists() else []

    def published(self):
        return [line for line in self.calls() if '"sign-blob"' in line or '"push"' in line or '"tag"' in line]

    def test_rollback_to_either_findings_schema_needs_no_bucket_report_or_observation_validator(self):
        for rel, run_number in (('20990101_1', 12), ('20990102_1', 13)):
            with self.subTest(rel=rel):
                result = self.resign(rel, run_number)
                self.assertNotIn('aws', self.calls())
                if sys.platform != 'linux':
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn('Linux sealed descriptors are required', result.stderr)
                    self.assertFalse(self.published())
                    continue
                self.assertEqual(result.returncode, 0, result.stderr)
                new = self.manifest_at('vn-' + rel)
                self.assertEqual({key: value for key, value in new.items() if key not in EXEMPT},
                                 {key: value for key, value in self.signed[rel].items() if key not in EXEMPT})
                self.assertEqual((new['commit'], new['sequence']), ('c' * 40, run_number))
                self.assertNotIn('heading_review', new)
                self.assertEqual(self.tags()['vn-production'], self.tags()['vn-' + rel])
        if sys.platform != 'linux':
            return
        cosign = [json.loads(line)['argv'] for line in self.calls() if line.startswith('{"tool": "cosign"')]
        verifies = [argv for argv in cosign if argv[0] == 'verify-blob']
        self.assertEqual([argv[0] for argv in cosign].count('sign-blob'), 2)
        self.assertTrue(verifies)
        for argv in verifies:
            self.assertEqual(argv[argv.index('--certificate-identity') + 1],
                             f'https://github.com/{REPOSITORY}/.github/workflows/corpus-release.yml@refs/heads/main')
        signs = [argv for argv in cosign if argv[0] == 'sign-blob']
        self.assertTrue(all(argv[-1].startswith('/proc/self/fd/') for argv in signs))

    @unittest.skipUnless(sys.platform == 'linux', 'Linux sealed handoff required')
    def test_failed_read_back_or_moved_tag_stops_before_production_moves(self):
        seeded = self.index.read_text()
        for tamper, message in (('layer', 'mismatch'), ('move', 'release tag')):
            with self.subTest(tamper=tamper):
                self.index.write_text(seeded)
                self.log.unlink(missing_ok=True)
                before = self.tags()['vn-production']
                result = self.resign('20990101_1', 12 if tamper == 'layer' else 13, tamper=tamper)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(message, result.stderr)
                self.assertEqual(self.tags()['vn-production'], before)
                self.assertFalse([line for line in self.calls() if '"tag"' in line])

    def test_wrong_report_pin_signs_and_tags_nothing(self):
        before = self.tags()
        result = self.resign('20990101_1', 12, report='0' * 64)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('report SHA-256', result.stderr)
        self.assertEqual(self.tags(), before)
        self.assertFalse([line for line in self.calls() if '"sign-blob"' in line or '"push"' in line or '"tag"' in line])

    def test_never_signed_release_refuses_at_the_pin(self):
        result = self.resign('20990104_1', 12, report='0' * 64)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('empty release SHA-256 signs only an already signed vn-20990104_1', result.stderr)
        self.assertFalse(Path(self.root / 'release-12').exists())


if __name__ == '__main__':
    unittest.main()
