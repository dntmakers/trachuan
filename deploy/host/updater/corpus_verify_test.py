import copy
import io
import json
from collections.abc import Mapping
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from updater.deploy_io import canonical, CommandError
from updater.deploy_verify import policy
from updater import deploy_corpus_verify as v
from updater import deploy_corpus_download as d
from updater.deploy_registry import layers
from updater.deploy_verify import release
from updater.verification_test import FIXTURE_POLICY


FIXTURE = Path(__file__).with_name('fixtures') / 'corpus-manifest.json'
LEXICAL_CASES = Path(__file__).resolve().parents[2] / 'testdata/recipes/lexical.json'


def manifest():
    return json.loads(FIXTURE.read_bytes())


class CaseInsensitiveHeaders(Mapping):
    def __init__(self, values):
        self.values = {key.lower(): value for key, value in values.items()}

    def __getitem__(self, key):
        return self.values[key.lower()]

    def __iter__(self):
        return iter(self.values)

    def __len__(self):
        return len(self.values)


def description(m):
    r = m['recipes']
    return dict(schema_versions=[4, 5, 6], dense_query_hash=r['dense']['query_hash'],
                running_query=dict(recipe_hash=r['dense']['query_hash'], recipe=r['dense']['query']),
                lexical_recipe=r['lexical'], retrieval_recipes=[r['retrieval']])


class CorpusVerificationTest(unittest.TestCase):
    def setUp(self):
        self.rules = json.loads(json.dumps(FIXTURE_POLICY))
        self.m = manifest()

    def test_manifest_fields_bind_dump_report_database_and_extensions(self):
        self.assertEqual(v.manifest(FIXTURE.read_bytes(), self.rules), self.m)
        changes = [dict(repository='attacker/repo'), dict(version=True), dict(sequence=0),
                   dict(database='auth'), dict(previous='invalid'), dict(country='us'),
                   dict(dump=dict(self.m['dump'], object='vn/other/corpus.dump')),
                   dict(dump=dict(self.m['dump'], sha256='bad')),
                   dict(dump=dict(self.m['dump'], size=True)),
                   dict(report=dict(self.m['report'], quality_pass=False)),
                   dict(report=dict(self.m['report'], dump_sha256='f'*64)),
                   dict(extensions=dict(vector='0.8.1', plpython3u='1.0'))]
        for change in changes:
            with self.subTest(change=change), self.assertRaises(ValueError):
                v.manifest(canonical(dict(self.m, **change)), self.rules)

    def test_bundle_shape_matches_published_layout(self):
        path = Path(__file__).resolve().parents[2] / 'testdata/release-manifests/law/sigstore'
        self.assertTrue(v.bundle_shape(json.loads((path / 'valid.json').read_bytes())))
        self.assertTrue(v.bundle_shape(json.loads((path / 'proof-only.json').read_bytes())))
        self.assertFalse(v.bundle_shape(json.loads((path / 'spoofed-legacy.json').read_bytes())))

    def test_law_rejects_legacy_and_ambiguous_bundles_before_cosign(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            path.joinpath('manifest.json').write_bytes(FIXTURE.read_bytes())
            values = (('empty-object', b'{}'),
                      ('legacy', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.2+json"}'),
                      ('duplicate', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","mediaType":"bad"}'),
                      ('nonfinite', b'{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","nested":{"x":NaN}}'),
                      ('utf16', '{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}'.encode('utf-16')),
                      ('oversized', b' ' * (2 * 1024 * 1024 + 1)))
            for name, data in values:
                path.joinpath('manifest.sigstore.json').write_bytes(data)
                calls = []
                with self.subTest(name=name), self.assertRaises(ValueError):
                    v.verify(path, self.rules, lambda args: calls.append(args))
                self.assertEqual(calls, [])

    def test_signature_binds_protected_main_identity_and_workflow_sha(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            path.joinpath('manifest.json').write_bytes(FIXTURE.read_bytes())
            path.joinpath('manifest.sigstore.json').write_bytes((Path(__file__).resolve().parents[2] / 'testdata/release-manifests/law/sigstore/valid.json').read_bytes())
            calls = []
            v.verify(path, self.rules, lambda args: calls.append(args))
            args = calls[0]
            for flag, value in [('--certificate-identity-regexp', self.rules['corpus_identity'][self.m['repository']]),
                                ('--certificate-github-workflow-repository', self.m['repository']),
                                ('--certificate-github-workflow-ref', 'refs/heads/main'),
                                ('--certificate-github-workflow-sha', self.m['commit'])]:
                self.assertEqual(args[args.index(flag)+1], value)
            self.assertFalse(any('--ignore' in a or '--insecure' in a for a in args))
            for reason in ('wrong identity', 'branch signer', 'wrong workflow sha'):
                def reject(args):
                    raise CommandError(reason)
                with self.subTest(reason=reason), self.assertRaises(CommandError):
                    v.verify(path, self.rules, reject)

    def test_compatibility_rejects_wrong_report_shapes(self):
        report = description(self.m)
        for bad in (None, {}, dict(report, running_query=None), dict(report, retrieval_recipes=[None]),
                    dict(report, retrieval_recipes=[{'abstention': None}]), dict(report, schema_versions=None)):
            with self.subTest(report=bad), self.assertRaises(ValueError):
                v.compatible(self.m, bad)

    def test_schema_refuses_and_recipe_difference_waits(self):
        report = description(self.m)
        self.assertTrue(v.compatible(self.m, report))
        for change in [dict(dense_query_hash='f'*64), dict(running_query={'recipe_hash':'f'*64}),
                       dict(lexical_recipe={}), dict(retrieval_recipes=[])]:
            self.assertFalse(v.compatible(self.m, dict(report, **change)))
        with self.assertRaises(ValueError):
            v.compatible(self.m, dict(report, schema_versions=[1]))

    def test_abstention_statuses_match_the_go_reader(self):
        report = description(self.m)
        base = report['retrieval_recipes'][0]
        combined = lambda recipe: dict(recipe, abstention=dict(recipe['abstention'], status='old-product+development'))
        for status, accepted in (('provisional-old-product', True), ('old-product+development', True),
                                 ('', False), ('other', False), ('PROVISIONAL-OLD-PRODUCT', False),
                                 ('Old-Product+Development', False), (' old-product+development', False),
                                 ('old-product+development\n', False), ('old-product development', False), (None, False)):
            recipe = dict(base, abstention=dict(base['abstention'], status=status))
            with self.subTest(status=status):
                if accepted:
                    self.assertEqual(v.uncalibrated(recipe)['abstention']['status'], status)
                else:
                    with self.assertRaises(ValueError):
                        v.uncalibrated(recipe)
        with self.assertRaises(ValueError):
            v.uncalibrated(dict(base, abstention={k: x for k, x in base['abstention'].items() if k != 'status'}))
        self.m['recipes']['retrieval'] = combined(base)
        self.assertFalse(v.compatible(self.m, report))
        self.assertTrue(v.compatible(self.m, dict(report, retrieval_recipes=[base, combined(base)])))
        self.m['recipes']['retrieval'] = dict(base, abstention=dict(base['abstention'], status='other'))
        with self.assertRaises(ValueError):
            v.compatible(self.m, report)
        self.m['recipes']['retrieval'] = base
        with self.assertRaises(ValueError):
            v.compatible(self.m, dict(report, retrieval_recipes=[dict(base, abstention=dict(base['abstention'], status='other'))]))

    def test_legacy_probe_serves_only_lexical_recipe_1_of_the_shared_cases(self):
        report = description(self.m)
        cases = json.loads(LEXICAL_CASES.read_bytes())
        self.assertTrue(any(case.get('legacy_probe') for case in cases))
        for case in cases:
            self.m['recipes']['lexical'] = v.decode_strict(case['recipe'], 'lexical recipe')
            with self.subTest(case=case['name']):
                self.assertEqual(v.compatible(self.m, report), case.get('legacy_probe', False))

    def test_recipe_comparison_refuses_equal_values_of_another_json_type(self):
        report = description(self.m)
        changes = (('lexical version', lambda r: r['lexical'].update(version=True)),
                   ('lexical dimensions', lambda r: r['lexical'].update(dimensions=float(r['lexical']['dimensions']))),
                   ('dense query dimensions', lambda r: r['dense']['query'].update(dimensions=float(r['dense']['query']['dimensions']))),
                   ('dense query special tokens', lambda r: r['dense']['query'].update(special_tokens=1)),
                   ('retrieval version', lambda r: r['retrieval'].update(version=float(r['retrieval']['version']))),
                   ('retrieval default', lambda r: r['retrieval'].update(default_in_force_only=1)))
        self.assertTrue(v.compatible(copy.deepcopy(self.m), report))
        for name, change in changes:
            changed = copy.deepcopy(self.m)
            change(changed['recipes'])
            with self.subTest(change=name):
                self.assertFalse(v.compatible(changed, report))

    def test_download_refuses_overflow_truncation_and_hash_mismatch(self):
        for data in (b'synthetic dump extra', b'short', b'x'*14):
            with self.subTest(data=data), tempfile.TemporaryDirectory() as directory:
                target = Path(directory)/'corpus.dump'
                with self.assertRaises(ValueError):
                    d.stream(io.BytesIO(data), target, self.m['dump'])
                self.assertFalse(target.exists())
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory)/'corpus.dump'
            d.stream(io.BytesIO(b'synthetic dump'), target, self.m['dump'])
            self.assertEqual(target.read_bytes(), b'synthetic dump')

    def test_instance_principal_download_uses_policy_location_and_no_retries(self):
        sdk = mock.Mock()
        client = sdk.object_storage.ObjectStorageClient.return_value
        client.head_object.return_value.headers = CaseInsensitiveHeaders(
            {'Content-Length': '14', 'ETag': '"revision-1"'})
        response = client.get_object.return_value
        response.headers = CaseInsensitiveHeaders(
            {'Content-Length': '14', 'Content-Range': 'bytes 0-13/14', 'ETag': '"revision-1"'})
        response.data.raw = io.BytesIO(b'synthetic dump')
        with tempfile.TemporaryDirectory() as directory:
            d.fetch(sdk, 'ap-singapore-1', 'syntheticnamespace', 'synthetic-bucket', self.m['dump'], Path(directory)/'corpus.dump')
        sdk.auth.signers.InstancePrincipalsSecurityTokenSigner.assert_called_once_with(
            retry_strategy=sdk.retry.NoneRetryStrategy.return_value,
            federation_client_retry_strategy=sdk.retry.NoneRetryStrategy.return_value)
        client = sdk.object_storage.ObjectStorageClient
        self.assertEqual(client.call_args.kwargs['config'], {'region':'ap-singapore-1'})
        self.assertEqual(client.return_value.get_object.call_args.args,
                         ('syntheticnamespace','synthetic-bucket',self.m['dump']['object']))

    def test_toc_rejects_code_and_unlisted_extensions_and_filters_extension_members(self):
        base = '1; 0 0 EXTENSION - vector \n2; 0 0 COMMENT - EXTENSION vector \n3; 0 0 EXTENSION - ltree \n4; 0 0 TABLE public document activator\n'
        selected = v.toc(base, self.rules['extensions'])
        self.assertNotIn('EXTENSION', selected)
        self.assertIn('TABLE public document', selected)
        for extra in ('5; 0 0 FUNCTION public evil() activator',
                      '5; 0 0 EVENT TRIGGER - evil activator',
                      '5; 0 0 EXTENSION - plpython3u',
                      '5; 0 0 PROCEDURE public evil() activator'):
            with self.subTest(extra=extra), self.assertRaises(ValueError):
                v.toc(base+extra+'\n', self.rules['extensions'])
        with self.assertRaises(ValueError):
            v.toc('malformed\n', self.rules['extensions'])
        with self.assertRaises(ValueError):
            v.toc(base+'5; 0 0 COMMENT - EXTENSION \n', self.rules['extensions'])

    def test_toc_refuses_comments_acls_and_labels_and_drops_database_metadata(self):
        base = '1; 0 0 EXTENSION - vector \n2; 0 0 EXTENSION - ltree \n4; 0 0 TABLE public document activator\n'
        for extra in ('5; 0 0 COMMENT - DATABASE corpus_vn_20990101 activator',
                      '5; 0 0 COMMENT public TABLE document activator',
                      '5; 0 0 COMMENT - SCHEMA public activator',
                      '5; 0 0 ACL - DATABASE corpus_vn_20990101 activator',
                      '5; 0 0 ACL public TABLE document activator',
                      '5; 0 0 DEFAULT ACL - DEFAULT PRIVILEGES FOR TABLES activator',
                      '5; 0 0 DEFAULT ACL public DEFAULT PRIVILEGES FOR TABLES activator',
                      '5; 0 0 SECURITY LABEL - DATABASE corpus_vn_20990101 activator'):
            with self.subTest(extra=extra), self.assertRaisesRegex(ValueError, 'unsafe dump TOC object'):
                v.toc(base + extra + '\n', self.rules['extensions'])
        selected = v.toc(base + '6; 1262 16384 DATABASE - corpus_vn_20990101 activator\n'
                         '7; 0 0 DATABASE PROPERTIES - corpus_vn_20990101 activator\n'
                         '8; 0 16500 DEFAULT public document id activator\n', self.rules['extensions'])
        self.assertNotIn('DATABASE', selected)
        self.assertIn('8; 0 16500 DEFAULT public document id activator', selected)

    def test_policy_rejects_unanchored_corpus_identity_and_extension_changes(self):
        for change in [dict(corpus_identity='.*'), dict(extensions=['vector','plpython3u']),
                       dict(release_namespace='../other'), dict(release_bucket='other/bucket')]:
            with tempfile.TemporaryDirectory() as directory:
                path = Path(directory)/'policy.json'
                path.write_bytes(canonical(dict(self.rules, **change)))
                with self.subTest(change=change), self.assertRaises(ValueError):
                    policy(path)

    def test_corpus_artifact_contains_only_manifest_and_signature(self):
        artifact = dict(artifactType='application/vnd.trachuan.corpus-release.v1', layers=[
            dict(digest='sha256:'+'a'*64, size=10,
                 annotations={'org.opencontainers.image.title': name})
            for name in ('manifest.json','manifest.sigstore.json')])
        self.assertEqual(set(layers(artifact, 'corpus-release')), {'manifest.json','manifest.sigstore.json'})
        artifact['layers'].append(dict(digest='sha256:'+'a'*64, size=10,
                                      annotations={'org.opencontainers.image.title':'corpus.dump'}))
        with self.assertRaises(ValueError):
            layers(artifact, 'corpus-release')

    def test_image_pair_is_refused_with_clear_result(self):
        image = json.loads(FIXTURE.with_name('manifest.json').read_bytes())
        image['corpus_release'] = dict(rel=self.m['rel'], manifest_hash='a'*64)
        with self.assertRaisesRegex(ValueError, 'paired corpus and image activation is not implemented'):
            release(canonical(image), self.rules)
