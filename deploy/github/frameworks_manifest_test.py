from repositories_test_support import enable_dual_policy as setUpModule

import copy
import importlib
import json
from pathlib import Path
import sys
import tempfile
import unittest

from frameworks_test_support import (COMMIT, PREVIOUS, REL, canonical, digest, link_previous, manifest_object,
                                     object_bytes, state, write_objects)

ROOT = Path(__file__).resolve().parents[2]
sys.path.append(str(ROOT / 'deploy/host'))
HOST = importlib.import_module('updater.deploy_frameworks_verify')
POLICY = importlib.import_module('updater.verification_test').FIXTURE_POLICY
IDENTITY = {name: '^https://github\\.com/' + name + '/\\.github/workflows/frameworks-release\\.yml@refs/heads/main$'
            for name in POLICY['repositories']}
RULES = dict(POLICY, frameworks=dict(repository='ghcr.io/dannyota/trachuan-corpus-release', identity=IDENTITY,
                                     namespace='syntheticnamespace', bucket='synthetic-frameworks', min_release_floor=40))


class FrameworksManifestTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_manifest')
        self.release = importlib.import_module('frameworks_release')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)

    def document(self, value=None, sequence=3, commit=COMMIT):
        value = value or state()
        facts = self.release.validate_release(REL, write_objects(self.path / 'objects', value))
        return self.module.document('dannyota/trachuan', commit, sequence, REL, facts)

    def test_document_has_the_exact_design_fields_and_values(self):
        value = state()
        data = self.document(value)
        self.assertEqual(json.loads(data), manifest_object(value))
        self.assertEqual(data, canonical(json.loads(data)))
        self.assertEqual(set(json.loads(data)), self.module.FIELDS)
        self.assertEqual(self.module.FIELDS, HOST.FIELDS)

    def test_signer_and_host_accept_the_same_schema_versions(self):
        self.assertEqual(set(self.release.SCHEMA_SHA256), set(HOST.SCHEMA_VERSIONS))
        self.assertEqual(HOST.SCHEMA_VERSIONS, (2, 3))
        for version in HOST.SCHEMA_VERSIONS:
            with self.subTest(version=version):
                data = self.document(state(schema_version=version))
                self.assertEqual(self.module.read_manifest(data)['schema_version'], version)
                self.assertEqual(HOST.manifest(data, RULES)['schema_version'], version)
        schema_one = canonical(dict(json.loads(self.document()), schema_version=1))
        with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
            self.module.read_manifest(schema_one)
        with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
            HOST.manifest(schema_one, RULES)

    def test_previous_is_the_named_release(self):
        value = link_previous(state(), state(PREVIOUS))
        self.assertEqual(json.loads(self.document(value))['previous'], PREVIOUS)

    def test_host_verifier_accepts_the_document_and_binds_the_frameworks_identity(self):
        data = self.document()
        self.assertEqual(HOST.manifest(data, RULES)['rel'], REL)
        directory = self.path / 'artifact'
        directory.mkdir()
        (directory / 'manifest.json').write_bytes(data)
        (directory / 'manifest.sigstore.json').write_bytes(
            (ROOT / 'deploy/testdata/release-manifests/frameworks/sigstore/valid.json').read_bytes())
        calls = []
        digest_value, obj = HOST.verify(directory, RULES, calls.append)
        self.assertEqual(digest_value, digest(data))
        self.assertEqual(obj['commit'], COMMIT)
        command = calls[0]
        self.assertEqual(command[command.index('--certificate-identity-regexp') + 1], IDENTITY['dannyota/trachuan'])
        self.assertEqual(command[command.index('--certificate-github-workflow-ref') + 1], 'refs/heads/main')

    def test_host_fixture_is_readable_by_the_workflow_validator(self):
        data = (ROOT / 'deploy/host/updater/fixtures/frameworks-manifest.json').read_bytes().rstrip(b'\n')
        self.assertEqual(self.module.read_manifest(data)['rel'], REL)

    def test_read_manifest_refuses_what_the_host_refuses(self):
        good = json.loads(self.document())
        changes = [
            (lambda m: m.update(extra=1), '^invalid frameworks manifest fields$', '^invalid frameworks manifest fields$'),
            (lambda m: m.pop('counts'), '^invalid frameworks manifest fields$', '^invalid frameworks manifest fields$'),
            (lambda m: m.update(corpus_kind='law'), '^invalid frameworks corpus_kind$', '^invalid frameworks corpus_kind$'),
            (lambda m: m.update(kind='other'), '^invalid frameworks kind$', '^invalid frameworks kind$'),
            (lambda m: m.update(version=2), '^invalid frameworks version$', '^invalid frameworks version$'),
            (lambda m: m.update(repository='evil/repo'), 'deploy policy', 'frameworks repository'),
            (lambda m: m.update(commit='z'), '^invalid frameworks commit$', '^invalid frameworks commit$'),
            (lambda m: m.update(rel='bad'), '^invalid frameworks release$', '^invalid frameworks release$'),
            (lambda m: m.update(database='frameworks_20990103'), '^frameworks database differs from release$', '^frameworks database mismatch$'),
            (lambda m: m.update(previous='bad'), '^invalid frameworks release$', '^invalid frameworks previous release$'),
            (lambda m: m.update(sequence=0), '^invalid frameworks sequence$', '^invalid frameworks sequence$'),
            (lambda m: m.update(sequence=True), '^invalid frameworks sequence$', '^invalid frameworks sequence$'),
            (lambda m: m.update(schema_version=0), '^unsupported frameworks schema version$', '^unsupported frameworks schema version$'),
            (lambda m: m.update(schema_version=1), '^unsupported frameworks schema version$', '^unsupported frameworks schema version$'),
            (lambda m: m.update(schema_version=4), '^unsupported frameworks schema version$', '^unsupported frameworks schema version$'),
            (lambda m: m.update(schema_version=True), '^unsupported frameworks schema version$', '^unsupported frameworks schema version$'),
            (lambda m: m['dump'].update(object='vn/x/corpus.dump'), '^invalid frameworks dump object$', '^frameworks dump object mismatch$'),
            (lambda m: m['dump'].update(sha256='x'), '^invalid dump hash$', '^invalid dump hash$'),
            (lambda m: m['dump'].update(size=0), '^invalid dump size$', '^invalid dump size$'),
            (lambda m: m['dump'].update(extra=1), '^invalid frameworks dump fields$', '^invalid frameworks dump fields$'),
            (lambda m: m['report'].update(quality_pass=False), '^invalid frameworks report fields$', '^frameworks report quality_pass required$'),
            (lambda m: m['report'].update(sha256='x'), '^invalid report hash$', '^invalid report hash$'),
            (lambda m: m.update(build_artifact_sha256='x'), '^invalid build artifact hash$', '^invalid build artifact hash$'),
            (lambda m: m['extensions'].pop('ltree'), '^expected exactly vector and ltree extensions$', '^unlisted or missing frameworks extension$'),
            (lambda m: m['extensions'].update(other='1.0'), '^expected exactly vector and ltree extensions$', '^unlisted or missing frameworks extension$'),
            (lambda m: m['extensions'].update(vector='latest'), '^invalid extension version$', '^invalid extension version$'),
            (lambda m: m['counts'].update(controls=0), '^invalid frameworks control count$', '^invalid frameworks controls count$'),
            (lambda m: m['counts'].update(extra=1), '^invalid frameworks counts$', '^invalid frameworks counts$'),
            (lambda m: m['recipes'].pop('chunk'), '^invalid frameworks recipe set$', '^invalid frameworks recipe set$'),
            (lambda m: m['recipes'].update(chunk={}), '^unknown frameworks recipe version: chunk$', '^unknown frameworks recipe version: chunk$'),
            (lambda m: m['recipes']['dense'].pop('query_hash'), '^invalid frameworks recipe fields: dense$', '^invalid frameworks recipe fields: dense$'),
            (lambda m: m['recipes']['dense']['query'].update(extra=1), '^invalid frameworks recipe fields: dense\\.query$', '^invalid frameworks recipe fields: dense\\.query$'),
            (lambda m: m['recipes']['lexical'].update(version=0), '^unknown frameworks recipe version: lexical$', '^unknown frameworks recipe version: lexical$'),
            (lambda m: m['recipes']['lexical'].update(k1=9007199254740993), '^invalid frameworks recipe value: lexical\\.k1$', '^invalid frameworks recipe value: lexical\\.k1$'),
            (lambda m: m['recipes']['retrieval'].pop('version'), '^unknown frameworks recipe version: retrieval$', '^unknown frameworks recipe version: retrieval$'),
            (lambda m: m.pop('downstream'), '^invalid frameworks manifest fields$', '^invalid frameworks manifest fields$'),
            (lambda m: m['downstream'].update(version=2), '^invalid frameworks downstream version$', '^invalid frameworks downstream version$'),
            (lambda m: m['downstream'].update(version=True), '^invalid frameworks downstream version$', '^invalid frameworks downstream version$'),
            (lambda m: m['downstream'].update(identity_sha256='A' * 64), '^invalid downstream identity hash$', '^invalid downstream identity hash$'),
            (lambda m: m['downstream'].update(changes_sha256='bad'), '^invalid downstream changes hash$', '^invalid downstream changes hash$'),
            (lambda m: m['downstream'].update(extra=1), '^invalid frameworks downstream fields$', '^invalid frameworks downstream fields$'),
        ]
        for index, (change, signer_pattern, host_pattern) in enumerate(changes):
            value = copy.deepcopy(good)
            change(value)
            with self.subTest(index=index):
                with self.assertRaisesRegex(ValueError, signer_pattern):
                    self.module.read_manifest(canonical(value))
                with self.assertRaisesRegex(ValueError, host_pattern):
                    HOST.manifest(canonical(value), RULES)

    def test_manifest_refuses_decimal_exponent_outside_parser_range(self):
        data = self.document().replace(b'"k1":1.2', b'"k1":1e9999999999999999999999')
        for read in (self.module.read_manifest, lambda raw: HOST.manifest(raw, RULES)):
            with self.subTest(reader=read), self.assertRaises(ValueError):
                read(data)

    def test_nonrecipe_sequence_keeps_4300_digit_limit(self):
        data = self.document().replace(b'"sequence":3', b'"sequence":' + b'9' * 401)
        self.assertEqual(len(str(self.module.read_manifest(data)['sequence'])), 401)
        self.assertEqual(len(str(HOST.manifest(data, RULES)['sequence'])), 401)

    def test_read_manifest_requires_canonical_bytes(self):
        data = self.document()
        with self.assertRaisesRegex(ValueError, '^frameworks manifest is not canonical JSON$'):
            self.module.read_manifest(data + b'\n')
        with self.assertRaisesRegex(ValueError, '^frameworks manifest is not canonical JSON$'):
            self.module.read_manifest(json.dumps(json.loads(data)).encode())
        with self.assertRaisesRegex(ValueError, '^frameworks manifest is not canonical JSON$'):
            self.module.read_manifest(data + b' ' * (1024 * 1024 - len(data)))
        with self.assertRaisesRegex(ValueError, '^invalid frameworks manifest size$'):
            self.module.read_manifest(data + b' ' * (1024 * 1024 + 1 - len(data)))
        with self.assertRaisesRegex(ValueError, '^invalid frameworks manifest fields$'):
            self.module.read_manifest(b'{"kind":' + b'[' * 899 + b'1' + b']' * 899 + b'}')
        with self.assertRaisesRegex(ValueError, '^JSON nesting limit$'):
            self.module.read_manifest(b'{"kind":' + b'[' * 900 + b'1' + b']' * 900 + b'}')
        self.assertEqual(self.module.read_manifest(data.replace(b'"sequence":3', b'"sequence":' + b'9' * 4300))['rel'], REL)
        with self.assertRaisesRegex(ValueError, '^invalid JSON$') as caught:
            self.module.read_manifest(data.replace(b'"sequence":3', b'"sequence":' + b'9' * 4301))
        self.assertIn('JSON integer too long', str(caught.exception.__cause__))

    def test_document_refuses_malformed_downstream_facts_with_value_error(self):
        facts = self.release.validate_release(REL, write_objects(self.path / 'objects', state()))
        for bad in (None, 123, ['bad'], 'bad'):
            with self.subTest(downstream=bad), self.assertRaisesRegex(ValueError, '^invalid frameworks downstream fields$'):
                self.module.document('dannyota/trachuan', COMMIT, 3, REL, facts._replace(downstream=bad))

    def test_document_refuses_schema_version_1(self):
        facts = self.release.validate_release(REL, write_objects(self.path / 'objects', state()))
        with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
            self.module.document('dannyota/trachuan', COMMIT, 3, REL,
                                 facts._replace(row=dict(facts.row, schema_version=1)))

    def test_law_manifest_is_refused(self):
        law = (ROOT / 'deploy/host/updater/fixtures/corpus-manifest.json').read_bytes().rstrip(b'\n')
        with self.assertRaisesRegex(ValueError, '^invalid frameworks manifest fields$'):
            self.module.read_manifest(law)

    def test_document_refuses_a_row_the_host_would_refuse(self):
        changes = [
            (lambda v: v['row'].update(version_count=0), '^invalid frameworks version count$'),
            (lambda v: v['row'].update(control_count=0), '^invalid frameworks control count$'),
            (lambda v: v['row']['extensions'].pop('ltree'), '^expected exactly vector and ltree extensions$'),
            (lambda v: v['row'].update(schema_version=0), '^schema_version$'),
            (lambda v: v['row']['dense_recipe'].pop('query_hash'), '^invalid frameworks recipe fields: dense$'),
            (lambda v: v['row']['retrieval_recipe'].pop('version'), '^retrieval_recipe$'),
            (lambda v: v['row']['lexical_recipe'].update(note='text'), '^invalid frameworks recipe fields: lexical$'),
            (lambda v: v['row']['dense_recipe']['query'].update(note='text'), '^invalid frameworks recipe fields: dense\\.query$'),
            (lambda v: v['row']['retrieval_recipe'].update(status='placeholder'), '^retrieval_recipe$'),
        ]
        for index, (change, pattern) in enumerate(changes):
            value = state()
            change(value)
            with self.subTest(index=index), self.assertRaisesRegex(ValueError, pattern):
                self.document(value)
        for commit, sequence, pattern in (('short', 3, '^invalid frameworks commit$'),
                                          (COMMIT, 0, '^invalid frameworks sequence$')):
            with self.subTest(commit=commit), self.assertRaisesRegex(ValueError, pattern):
                self.document(commit=commit, sequence=sequence)

    def test_report_hash_is_of_the_exact_report_bytes(self):
        value = state()
        self.assertEqual(json.loads(self.document(value))['report']['sha256'], digest(object_bytes(value)['report.json']))


if __name__ == '__main__':
    unittest.main()
