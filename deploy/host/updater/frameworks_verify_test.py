from updater.test_user_support import fake_runner
import json
from pathlib import Path
import tempfile
import unittest

from updater.corpus_verify_test import FIXTURE as LAW_FIXTURE
from updater.deploy_corpus_database import Database
from updater.deploy_corpus_kind import FRAMEWORKS, LAW
from updater.deploy_corpus_verify import manifest as law_manifest
from updater import deploy_frameworks_verify as v
from updater.deploy_host import Host
from updater.deploy_io import canonical, CommandError
from updater.deploy_store import Paths
from updater.deploy_verify import policy
from updater.verification_test import FIXTURE_POLICY


FIXTURE = Path(__file__).with_name('fixtures') / 'frameworks-manifest.json'
POLICY = Path(__file__).parents[1] / 'deploy-policy.json'
NESTED = b'{"kind":' + b'[' * 500000 + b']' * 500000 + b'}'
BLOCK = dict(repository='ghcr.io/dannyota/trachuan-corpus-release',
             identity={name: '^https://github\\.com/' + name + '/\\.github/workflows/frameworks-release\\.yml@refs/heads/main$'
                       for name in FIXTURE_POLICY['repositories']},
             namespace='syntheticnamespace', bucket='synthetic-frameworks', min_release_floor=40)


def manifest():
    return json.loads(FIXTURE.read_bytes())


def rules():
    return dict(json.loads(json.dumps(FIXTURE_POLICY)), frameworks=dict(BLOCK))


def description(m):
    return dict(schema_versions=[2], retrieval_recipe_versions=[m['recipes']['retrieval']['version']],
                lexical_recipe_versions=[m['recipes']['lexical']['version']],
                query_recipe_hash=m['recipes']['dense']['query_hash'])


class FrameworksPolicyTest(unittest.TestCase):
    def load(self, value):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'policy.json'
            path.write_bytes(canonical(value))
            return policy(path)

    def test_block_is_optional_and_validated_as_closed_shape(self):
        expected = dict(repository='ghcr.io/dntmakers/trachuan-corpus-release',
                        identity={'dntmakers/trachuan': '^https://github\\.com/dntmakers/trachuan/\\.github/workflows/frameworks-release\\.yml@refs/heads/main$'},
                        namespace='axj58m4cpgbr', bucket='trachuan-frameworks-releases', min_release_floor=67)
        self.assertEqual(self.load(json.loads(POLICY.read_bytes())).get('frameworks'), expected)
        base = json.loads(json.dumps(FIXTURE_POLICY))
        base.pop('frameworks', None)
        self.assertNotIn('frameworks', self.load(base))
        self.assertEqual(self.load(dict(base, frameworks=BLOCK))['frameworks'], BLOCK)
        changes = [dict(extra=1), dict(identity='.*'), dict(identity=base['corpus_identity']),
                   dict(identity='^(unclosed$'), dict(repository='docker.io/evil/release'),
                   dict(namespace='../other'), dict(bucket='other/bucket'), dict(min_release_floor=0),
                   dict(min_release_floor=True), dict(min_release_floor='40')]
        for change in changes:
            with self.subTest(change=change), self.assertRaises(ValueError):
                self.load(dict(base, frameworks=dict(BLOCK, **change)))
        for value in (None, [], {}, {key: BLOCK[key] for key in list(BLOCK)[1:]}):
            with self.subTest(value=value), self.assertRaises(ValueError):
                self.load(dict(base, frameworks=value))


class FrameworksVerificationTest(unittest.TestCase):
    def setUp(self):
        self.rules = rules()
        self.m = manifest()

    def test_manifest_field_set_is_closed_and_bound_to_kind_and_names(self):
        self.assertEqual(v.manifest(FIXTURE.read_bytes(), self.rules), self.m)
        self.assertIsNone(v.manifest(canonical(dict(self.m, previous=None)), self.rules)['previous'])
        self.assertEqual(v.manifest(canonical(dict(self.m, rel='20990102_12', database='frameworks_20990102_12',
            dump=dict(self.m['dump'], object='frameworks/20990102_12/frameworks.dump'))), self.rules)['rel'], '20990102_12')
        recipes = self.m['recipes']
        changes = [dict(corpus_kind='law'), dict(corpus_kind=None), dict(kind='trachuan.image-release'),
                   dict(version=True), dict(repository='attacker/repo'), dict(commit='short'),
                   dict(database='corpus_vn_20990102'), dict(database='frameworks_20990103'),
                   dict(previous='bad'), dict(previous=''), dict(previous='20990101_0'),
                   dict(previous='20990101_01'), dict(previous='20990230'), dict(previous='00000101'), dict(sequence=0), dict(sequence=True),
                   dict(schema_version=0), dict(schema_version=1), dict(schema_version=4),
                   dict(schema_version=True), dict(schema_version='2'),
                   dict(dump=dict(self.m['dump'], object='vn/20990102/corpus.dump')),
                   dict(dump=dict(self.m['dump'], sha256='bad')), dict(dump=dict(self.m['dump'], size=0)),
                   dict(dump=dict(self.m['dump'], extra=1)), dict(report=dict(self.m['report'], quality_pass=False)),
                   dict(report=dict(self.m['report'], extra=1)), dict(build_artifact_sha256='bad'),
                   dict(extensions=dict(vector='0.8.1', plpython3u='1.0')), dict(extensions=dict(vector='x', ltree='1.3')),
                   dict(counts=dict(versions=3)), dict(counts=dict(versions=3, controls=1612, text=1)),
                   dict(counts=dict(versions=0, controls=1612)), dict(counts=dict(versions=3, controls=True)),
                   dict(downstream=dict(self.m['downstream'], version=2)),
                   dict(downstream=dict(self.m['downstream'], version=True)),
                   dict(downstream=dict(self.m['downstream'], identity_sha256='A' * 64)),
                   dict(downstream=dict(self.m['downstream'], changes_sha256='bad')),
                   dict(downstream=dict(self.m['downstream'], extra=1)),
                   dict(recipes={k: recipes[k] for k in ('dense', 'chunk', 'lexical')}),
                   dict(recipes=dict(recipes, extra={'version': 1})), dict(recipes=dict(recipes, chunk={})),
                   dict(recipes=dict(recipes, dense=dict(recipes['dense'], query_hash='bad'))),
                   dict(recipes=dict(recipes, lexical=dict(recipes['lexical'], version='1'))),
                   dict(recipes=dict(recipes, retrieval={k: x for k, x in recipes['retrieval'].items() if k != 'version'}))]
        for change in changes:
            with self.subTest(change=change), self.assertRaises(ValueError):
                v.manifest(canonical(dict(self.m, **change)), self.rules)
        for rel in ('2099010', '20990102_0', '20990102_01', '20990102_123', '20990230', '00000101', '20990102-1'):
            with self.subTest(rel=rel), self.assertRaises(ValueError):
                v.manifest(canonical(dict(self.m, rel=rel, database='frameworks_' + rel,
                                          dump=dict(self.m['dump'], object='frameworks/' + rel + '/frameworks.dump'))),
                           self.rules)
        for key in ('counts', 'previous', 'corpus_kind', 'downstream'):
            with self.subTest(missing=key), self.assertRaises(ValueError):
                v.manifest(canonical({k: x for k, x in self.m.items() if k != key}), self.rules)
        with self.assertRaises(ValueError):
            v.manifest(canonical(dict(self.m, country='vn')), self.rules)
        raw = FIXTURE.read_bytes()
        with self.assertRaisesRegex(ValueError, '^frameworks manifest is not canonical JSON$'):
            v.manifest(raw + b'\n', self.rules)
        with self.assertRaisesRegex(ValueError, '^frameworks manifest is not canonical JSON$'):
            v.manifest(raw + b' ' * (1024 * 1024 - len(raw)), self.rules)
        with self.assertRaisesRegex(ValueError, '^frameworks manifest too large$'):
            v.manifest(raw + b' ' * (1024 * 1024 + 1 - len(raw)), self.rules)
        with self.assertRaisesRegex(ValueError, '^invalid frameworks manifest fields$'):
            v.manifest(b'{"kind":' + b'[' * 899 + b'1' + b']' * 899 + b'}', self.rules)
        with self.assertRaisesRegex(ValueError, '^JSON nesting limit$'):
            v.manifest(b'{"kind":' + b'[' * 900 + b'1' + b']' * 900 + b'}', self.rules)
        self.assertEqual(v.manifest(raw.replace(b'"sequence":3', b'"sequence":' + b'9' * 4300), self.rules)['rel'], self.m['rel'])
        with self.assertRaisesRegex(ValueError, '^invalid frameworks manifest JSON$') as caught:
            v.manifest(raw.replace(b'"sequence":3', b'"sequence":' + b'9' * 4301), self.rules)
        self.assertIn('JSON integer too long', str(caught.exception.__cause__))

    def test_manifest_refuses_policy_without_frameworks_identity(self):
        no_block = dict(self.rules)
        no_block.pop('frameworks')
        missing_repo = dict(self.rules, frameworks=dict(self.rules['frameworks'], identity={'other/repo': '^x$'}))
        empty_identity = dict(self.rules, frameworks=dict(self.rules['frameworks'],
                                                          identity={self.m['repository']: ''}))
        for name, bad_rules in (('no-block', no_block), ('missing-repo', missing_repo), ('empty', empty_identity)):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, '^frameworks policy identity missing$'):
                v.manifest(FIXTURE.read_bytes(), bad_rules)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            path.joinpath('manifest.json').write_bytes(FIXTURE.read_bytes())
            path.joinpath('manifest.sigstore.json').write_bytes(
                (Path(__file__).resolve().parents[2] / 'testdata/release-manifests/frameworks/sigstore/valid.json').read_bytes())
            calls = []
            with self.assertRaisesRegex(ValueError, '^frameworks policy identity missing$'):
                v.verify(path, no_block, calls.append)
            self.assertEqual(calls, [])

    def test_schema_versions_are_closed_and_wait_for_image_support(self):
        self.assertEqual(v.SCHEMA_VERSIONS, (2, 3))
        with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
            v.manifest(canonical(dict(self.m, schema_version=1)), self.rules)
        report = description(self.m)
        self.assertTrue(v.compatible(self.m, report))
        self.assertFalse(v.compatible(self.m, dict(report, schema_versions=[1])))
        self.assertFalse(v.compatible(self.m, dict(report, schema_versions=[3])))
        three = dict(self.m, schema_version=3)
        self.assertEqual(v.manifest(canonical(three), self.rules)['schema_version'], 3)
        self.assertFalse(v.compatible(three, dict(report, schema_versions=[2])))
        self.assertTrue(v.compatible(three, dict(report, schema_versions=[2, 3])))

    def test_manifest_reads_all_retrieval_four_vectors(self):
        path = Path(__file__).resolve().parents[2] / 'github/testdata/frameworks-recipe-vectors.json'
        vectors = json.loads(path.read_text())['retrieval_four']['measured_json']
        for name, raw in vectors.items():
            recipes = json.loads(json.dumps(self.m['recipes']))
            recipes['retrieval'] = json.loads(raw)
            data = canonical(dict(self.m, recipes=recipes))
            with self.subTest(name=name):
                if name == 'valid':
                    self.assertEqual(v.manifest(data, self.rules)['recipes']['retrieval'], recipes['retrieval'])
                else:
                    with self.assertRaises(ValueError):
                        v.manifest(data, self.rules)

    def test_manifest_refuses_unknown_recipe_fields(self):
        recipes = json.loads(json.dumps(self.m['recipes']))
        recipes['dense']['query']['private'] = 'LICENSED-SENTINEL'
        with self.assertRaises(ValueError) as caught:
            v.manifest(canonical(dict(self.m, recipes=recipes)), self.rules)
        self.assertNotIn('LICENSED-SENTINEL', str(caught.exception))

    def test_manifest_refuses_out_of_range_number_before_signature(self):
        recipes = json.loads(json.dumps(self.m['recipes']))
        recipes['retrieval']['rrf']['dense_weight'] = 10**400
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            path.joinpath('manifest.json').write_bytes(canonical(dict(self.m, recipes=recipes)))
            calls = []
            with self.assertRaisesRegex(ValueError, '^invalid frameworks recipe value: retrieval.rrf.dense_weight$'):
                v.verify(path, self.rules, lambda args: calls.append(args))
            self.assertEqual(calls, [])

    def test_deeply_nested_or_undecodable_manifest_is_a_verification_refusal(self):
        for data in (NESTED, b'\xff\xfe', b'{"kind": NaN', b''):
            for verifier, message in ((v.manifest, 'invalid frameworks manifest JSON'),
                                      (law_manifest, 'invalid corpus manifest JSON')):
                with self.subTest(data=data[:12], verifier=message), self.assertRaisesRegex(ValueError, '^' + message + '$'):
                    verifier(data, self.rules)

    def test_law_and_frameworks_verifiers_refuse_each_others_manifests(self):
        with self.assertRaises(ValueError):
            law_manifest(FIXTURE.read_bytes(), self.rules)
        with self.assertRaises(ValueError):
            v.manifest(LAW_FIXTURE.read_bytes(), self.rules)
        law = json.loads(LAW_FIXTURE.read_bytes())
        with self.assertRaises(ValueError):
            law_manifest(canonical(dict(law, corpus_kind='law')), self.rules)
        with self.assertRaises(ValueError):
            law_manifest(canonical(dict(law, corpus_kind='frameworks')), self.rules)

    def test_frameworks_rejects_legacy_and_ambiguous_bundles_before_cosign(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            path.joinpath('manifest.json').write_bytes(FIXTURE.read_bytes())
            spoofed = (Path(__file__).resolve().parents[2] / 'testdata/release-manifests/law/sigstore/spoofed-legacy.json').read_bytes()
            values = (('empty-object', b'{}', '^unsupported frameworks bundle format$'),
                      ('legacy', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.2+json"}', '^unsupported frameworks bundle format$'),
                      ('spoofed-legacy', spoofed, '^unsupported frameworks bundle format$'),
                      ('duplicate', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","mediaType":"bad"}', '^invalid frameworks bundle JSON$'),
                      ('nonfinite', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","nested":{"x":NaN}}', '^invalid frameworks bundle JSON$'),
                      ('utf16', '{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}'.encode('utf-16'), 'codec'),
                      ('oversized', b' ' * (2 * 1024 * 1024 + 1), '^frameworks bundle too large$'))
            for name, data, pattern in values:
                path.joinpath('manifest.sigstore.json').write_bytes(data)
                calls = []
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, pattern):
                    v.verify(path, self.rules, lambda args: calls.append(args))
                self.assertEqual(calls, [])

    def test_signature_uses_frameworks_identity_main_ref_and_commit(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            path.joinpath('manifest.json').write_bytes(FIXTURE.read_bytes())
            path.joinpath('manifest.sigstore.json').write_bytes(
                (Path(__file__).resolve().parents[2] / 'testdata/release-manifests/frameworks/sigstore/valid.json').read_bytes())
            calls = []
            digest, obj = v.verify(path, self.rules, lambda args: calls.append(args))
            self.assertEqual(obj, self.m)
            args = calls[0]
            for flag, value in [('--certificate-identity-regexp', BLOCK['identity'][self.m['repository']]),
                                ('--certificate-github-workflow-repository', self.m['repository']),
                                ('--certificate-github-workflow-ref', 'refs/heads/main'),
                                ('--certificate-github-workflow-sha', self.m['commit']),
                                ('--certificate-oidc-issuer', self.rules['issuer'])]:
                self.assertEqual(args[args.index(flag) + 1], value)
            self.assertNotIn(self.rules['corpus_identity'][self.m['repository']], args)
            def reject(args):
                raise CommandError('wrong identity')
            with self.assertRaises(CommandError):
                v.verify(path, self.rules, reject)

    def test_compatibility_parses_closed_report_and_waits_on_any_difference(self):
        report = description(self.m)
        self.assertTrue(v.compatible(self.m, report))
        for change in (dict(schema_versions=[1]), dict(schema_versions=[3]), dict(retrieval_recipe_versions=[1, 3]),
                       dict(lexical_recipe_versions=[]), dict(query_recipe_hash='f' * 64)):
            with self.subTest(change=change):
                self.assertFalse(v.compatible(self.m, dict(report, **change)))
        for bad in (dict(report, extra=1), {k: x for k, x in report.items() if k != 'query_recipe_hash'},
                    dict(report, schema_versions=[True]), dict(report, schema_versions=1),
                    dict(report, lexical_recipe_versions=['1']), dict(report, query_recipe_hash='bad'), []):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                v.compatible(self.m, bad)

    def test_release_check_runs_through_law_podman_invocation_with_kind(self):
        with tempfile.TemporaryDirectory() as directory:
            calls = []
            @fake_runner
            def runner(args, **kwargs):
                if args[:2] == ['podman', 'rm']:
                    return b''
                if args[:2] == ['podman', 'ps']:
                    return b''
                calls.append(args)
                return canonical(description(self.m))
            host = Host(Paths(Path(directory)), runner)
            self.assertEqual(Database(host, self.rules, FRAMEWORKS).describe('server-image'), description(self.m))
            Database(host, self.rules, LAW).describe('server-image')
            frameworks, law = calls
            self.assertNotEqual(frameworks[3], law[3])
            frameworks[3] = law[3]
            frameworks[5] = law[5]
            self.assertEqual(frameworks, law + ['--kind', 'frameworks'])
            self.assertEqual(law[-2:], ['server-image', 'release-check'])


if __name__ == '__main__':
    unittest.main()
