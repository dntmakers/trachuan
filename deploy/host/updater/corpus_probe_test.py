import copy
import json
from pathlib import Path
import unittest

from updater import deploy_corpus_probe as probe
from updater import deploy_corpus_recipe_shapes as shapes
from updater import deploy_corpus_verify as verify
from updater.corpus_projection_test import schema9
from updater.corpus_verify_test import LEXICAL_CASES, manifest
from updater.deploy_corpus_kind import FRAMEWORKS, LAW
from updater.deploy_io import canonical, CommandError
from updater.law_restore_test import LawFixture
from updater.world_test import LawCase


SHARED = Path(__file__).resolve().parents[2] / 'testdata/release-check'
LEGACY = Path(__file__).with_name('fixtures') / 'release-check-report.json'
RETRIEVAL_CASES = Path(__file__).resolve().parents[2] / 'testdata/recipes/retrieval.json'
MODES = (('law-supported.json', 'describe'), ('law-supported-database.json', 'database'),
         ('law-supported-stdin.json', 'stdin'))


def shared(name):
    return (SHARED / name).read_bytes()


def described():
    return json.loads(shared('law-supported.json'))


def without(value, key):
    return {k: v for k, v in value.items() if k != key}


def abstention(policy, **values):
    return dict(policy, abstention=dict(policy['abstention'], **values))


class ProbeShapeTest(unittest.TestCase):
    def test_go_fixtures_parse_only_in_their_modes(self):
        for name, mode in MODES:
            with self.subTest(name=name):
                self.assertEqual(probe.parse(shared(name), mode), json.loads(shared(name)))
        self.assertEqual(probe.parse(shared('law-supported.json'), 'database'), described())
        for name, mode in (('law-supported-database.json', 'describe'), ('law-supported-stdin.json', 'describe'),
                           ('law-supported-stdin.json', 'database'), ('law-supported.json', 'stdin'),
                           ('law-supported-database.json', 'stdin')):
            with self.subTest(name=name, mode=mode), self.assertRaises(ValueError):
                probe.parse(shared(name), mode)
        with self.assertRaises(KeyError):
            probe.parse(shared('law-supported.json'), 'legacy')

    def test_legacy_and_version_2_responses_never_cross(self):
        for _, mode in MODES:
            with self.subTest(mode=mode), self.assertRaises(ValueError):
                probe.parse(LEGACY.read_bytes(), mode)
        for name, _ in MODES:
            with self.subTest(name=name), self.assertRaises(ValueError):
                verify.compatible(manifest(), verify.decode_report(shared(name)))
        with self.assertRaises(ValueError):
            probe.compatible(manifest(), verify.decode_report(LEGACY.read_bytes()))

    def test_entry_shapes_match_the_go_decoders(self):
        for path, check in ((LEXICAL_CASES, shapes.lexical_recipe), (RETRIEVAL_CASES, shapes.retrieval_recipe)):
            for case in json.loads(path.read_bytes()):
                try:
                    shaped = check(verify.decode_strict(case['recipe'], 'recipe'))
                except ValueError:
                    shaped = False
                with self.subTest(table=path.name, case=case['name']):
                    self.assertEqual(shaped, case.get('decode', False))

    def test_entries_and_running_recipe_are_closed_objects(self):
        base = described()
        lexical, retrieval = base['lexical_recipes'], base['retrieval_recipes']
        running = base['running_query']
        changes = {
            'lexical extra field': dict(base, lexical_recipes=[dict(lexical[0], note='x')]),
            'lexical missing field': dict(base, lexical_recipes=[without(lexical[0], 'collision')]),
            'lexical dimensions as a float': dict(base, lexical_recipes=[dict(lexical[0], dimensions=1048576.0)]),
            'lexical null input': dict(base, lexical_recipes=[dict(lexical[0], input=None)]),
            'retrieval extra field': dict(base, retrieval_recipes=[dict(retrieval[0], note='x')]),
            'retrieval extra ann field': dict(base, retrieval_recipes=[dict(retrieval[0], ann=dict(retrieval[0]['ann'], note='x'))]),
            'retrieval missing rrf field': dict(base, retrieval_recipes=[dict(retrieval[0], rrf=without(retrieval[0]['rrf'], 'k'))]),
            'retrieval k as a float': dict(base, retrieval_recipes=[dict(retrieval[0], rrf=dict(retrieval[0]['rrf'], k=60.0))]),
            'retrieval empty sibling merge': dict(base, retrieval_recipes=[dict(retrieval[0], sibling_merge='')]),
            'retrieval routing as a number': dict(base, retrieval_recipes=[dict(retrieval[0], routing=1)]),
            'running recipe extra field': dict(base, running_query=dict(running, recipe=dict(running['recipe'], note='x'))),
            'running recipe missing field': dict(base, running_query=dict(running, recipe=without(running['recipe'], 'model'))),
            'running recipe dimensions as a string': dict(base, running_query=dict(running, recipe=dict(running['recipe'], dimensions='1024'))),
            'running recipe special tokens as a number': dict(base, running_query=dict(running, recipe=dict(running['recipe'], special_tokens=1))),
            'running recipe null model': dict(base, running_query=dict(running, recipe=dict(running['recipe'], model=None))),
        }
        for name, value in changes.items():
            with self.subTest(change=name), self.assertRaises(ValueError):
                probe.parse(canonical(value), 'describe')

    def test_closed_shape_refusals(self):
        base = described()
        lexical, retrieval = base['lexical_recipes'], base['retrieval_recipes']
        running = base['running_query']
        nine = retrieval + [dict(retrieval[0], version=6)]
        changes = {
            'missing version': without(base, 'version'),
            'version 1': dict(base, version=1),
            'version 3': dict(base, version=3),
            'version as a string': dict(base, version='2'),
            'version as a boolean': dict(base, version=True),
            'version as a float': dict(base, version=2.0),
            'singular lexical field beside the array': dict(base, lexical_recipe=lexical[0]),
            'singular lexical field instead of the array': dict(without(base, 'lexical_recipes'), lexical_recipe=lexical[0]),
            'missing retrieval': without(base, 'retrieval_recipes'),
            'unknown field': dict(base, extra=1),
            'auth version outside the stdin mode': dict(base, auth_schema_version=12),
            'projection outside the database mode': dict(base, changes_projection={}),
            'empty lexical': dict(base, lexical_recipes=[]),
            'empty retrieval': dict(base, retrieval_recipes=[]),
            'lexical as an object': dict(base, lexical_recipes=lexical[0]),
            'retrieval as an object': dict(base, retrieval_recipes=retrieval[0]),
            'duplicate lexical': dict(base, lexical_recipes=[lexical[0], lexical[0]]),
            'duplicate lexical in another key order': dict(base, lexical_recipes=[lexical[0], dict(reversed(list(lexical[0].items())))]),
            'duplicate retrieval': dict(base, retrieval_recipes=[retrieval[0], retrieval[0]]),
            'nine retrieval policies': dict(base, retrieval_recipes=nine),
            'lexical entry not an object': dict(base, lexical_recipes=[None]),
            'empty lexical entry': dict(base, lexical_recipes=[{}]),
            'lexical version as a string': dict(base, lexical_recipes=[dict(lexical[0], version='1')]),
            'lexical version as a boolean': dict(base, lexical_recipes=[dict(lexical[0], version=True)]),
            'retrieval version as a float': dict(base, retrieval_recipes=[dict(retrieval[0], version=2.0)]),
            'retrieval without abstention': dict(base, retrieval_recipes=[without(retrieval[0], 'abstention')]),
            'retrieval threshold': dict(base, retrieval_recipes=[abstention(retrieval[0], threshold=0.5)]),
            'retrieval calibration hash': dict(base, retrieval_recipes=[abstention(retrieval[0], calibration_sha256='a' * 64)]),
            'unknown status': dict(base, retrieval_recipes=[abstention(retrieval[0], status='other')]),
            'missing status': dict(base, retrieval_recipes=[dict(retrieval[0], abstention=without(retrieval[0]['abstention'], 'status'))]),
            'empty schema versions': dict(base, schema_versions=[]),
            'schema version as a string': dict(base, schema_versions=['4']),
            'schema version as a boolean': dict(base, schema_versions=[True]),
            'duplicate schema version': dict(base, schema_versions=[4, 4]),
            'uppercase dense hash': dict(base, dense_query_hash=base['dense_query_hash'].upper()),
            'running query extra field': dict(base, running_query=dict(running, extra=1)),
            'running query protocol 2': dict(base, running_query=dict(running, protocol_version=2)),
            'running query protocol as a boolean': dict(base, running_query=dict(running, protocol_version=True)),
            'running query without a hash': dict(base, running_query=without(running, 'recipe_hash')),
            'running query empty recipe': dict(base, running_query=dict(running, recipe={})),
            'not an object': [base],
        }
        for name, value in changes.items():
            with self.subTest(change=name), self.assertRaises(ValueError):
                probe.parse(canonical(value), 'describe')
        stdin = json.loads(shared('law-supported-stdin.json'))
        for value in (without(stdin, 'auth_schema_version'), dict(stdin, auth_schema_version=0),
                      dict(stdin, auth_schema_version=-1), dict(stdin, auth_schema_version=True),
                      dict(stdin, auth_schema_version='12'), dict(stdin, auth_schema_version=12.0)):
            with self.subTest(stdin=value.get('auth_schema_version')), self.assertRaises(ValueError):
                probe.parse(canonical(value), 'stdin')
        text = shared('law-supported.json').decode()
        for name, raw in (('duplicate top-level key', text.replace('{"version":2', '{"version":2,"version":2', 1)),
                          ('duplicate nested key', text.replace('"version":1,', '"version":1,"version":1,', 1)),
                          ('nonfinite', text.replace('"k1":1.2', '"k1":NaN', 1)), ('trailing value', text + '{}'),
                          ('truncated', text[:100]), ('empty', '')):
            with self.subTest(raw=name), self.assertRaises(ValueError):
                probe.parse(raw.encode(), 'describe')


class ProbeCompatibilityTest(unittest.TestCase):
    def setUp(self):
        self.m = manifest()
        self.report = probe.parse(shared('law-supported.json'), 'describe')

    def test_lexical_set_membership_matches_the_shared_cases(self):
        cases = json.loads(LEXICAL_CASES.read_bytes())
        self.assertLessEqual({'recipe 1', 'recipe 2'}, {case['name'] for case in cases if case.get('accept')})
        for case in cases:
            self.m['recipes']['lexical'] = verify.decode_strict(case['recipe'], 'lexical recipe')
            with self.subTest(case=case['name']):
                self.assertEqual(probe.compatible(self.m, self.report), case.get('accept', False))

    def test_every_advertised_policy_matches_with_and_without_calibration(self):
        statuses = set()
        for policy in self.report['retrieval_recipes']:
            statuses.add((policy['version'], policy['abstention']['status']))
            for value in (policy, abstention(policy, threshold=0.25, calibration_sha256='b' * 64)):
                self.m['recipes']['retrieval'] = copy.deepcopy(value)
                with self.subTest(version=policy['version'], status=policy['abstention']['status']):
                    self.assertTrue(probe.compatible(self.m, self.report))
        self.assertEqual(statuses, {(v, s) for v in (2, 3, 4, 5) for s in verify.ABSTENTION_STATUSES})

    def test_full_policy_and_status_decide_retrieval_compatibility(self):
        base = next(p for p in self.report['retrieval_recipes'] if p['version'] == 4)
        unadvertised = (dict(base, routing='vn-number/2'), dict(base, version=5), dict(base, version=6),
                        dict(base, document_cap=6))
        for value in unadvertised:
            self.m['recipes']['retrieval'] = abstention(value, threshold=0.5, calibration_sha256='a' * 64)
            with self.subTest(value=value):
                self.assertFalse(probe.compatible(self.m, self.report))
        for value in (dict(base, default_in_force_only=1), dict(base, rrf=dict(base['rrf'], k=60.0))):
            self.m['recipes']['retrieval'] = abstention(value, threshold=0.5, calibration_sha256='a' * 64)
            with self.subTest(malformed=value), self.assertRaises(ValueError):
                probe.compatible(self.m, self.report)
        for status in ('other', '', None, 'PROVISIONAL-OLD-PRODUCT'):
            self.m['recipes']['retrieval'] = abstention(base, status=status)
            with self.subTest(status=status), self.assertRaises(ValueError):
                probe.compatible(self.m, self.report)

    def test_retrieval_policy_membership_matches_the_shared_cases(self):
        cases = json.loads(RETRIEVAL_CASES.read_bytes())
        self.assertLessEqual({'recipe 5 provisional-old-product', 'recipe 5 old-product+development'},
                             {case['name'] for case in cases if case.get('accept')})
        for case in cases:
            with self.subTest(case=case['name']):
                try:
                    self.m['recipes']['retrieval'] = verify.decode_strict(case['recipe'], 'retrieval recipe')
                    served = probe.compatible(self.m, self.report)
                except ValueError:
                    served = False
                self.assertEqual(served, case.get('accept', False))

    def test_version_2_removes_only_well_typed_calibration_fields(self):
        base = self.report['retrieval_recipes'][0]
        for values in (dict(threshold=0.5), dict(threshold=0), dict(threshold=1), dict(calibration_sha256='a' * 64),
                       dict(threshold=0.5, calibration_sha256='a' * 64)):
            with self.subTest(values=values):
                self.assertEqual(probe.uncalibrated(abstention(base, **values)), base)
                self.assertEqual(verify.uncalibrated(abstention(base, **values)), base)
        for values in (dict(threshold=None), dict(threshold='0.5'), dict(threshold=True), dict(threshold=[0.5]),
                       dict(calibration_sha256=None), dict(calibration_sha256=''), dict(calibration_sha256=1)):
            with self.subTest(values=values):
                with self.assertRaises(ValueError):
                    probe.uncalibrated(abstention(base, **values))
                self.assertEqual(verify.uncalibrated(abstention(base, **values)), base)
            self.m['recipes']['retrieval'] = abstention(base, **values)
            with self.subTest(values=values, path='compatible'):
                with self.assertRaises(ValueError):
                    probe.compatible(self.m, self.report)

    def test_schema_dense_and_live_query_checks_are_preserved(self):
        self.assertTrue(probe.compatible(self.m, self.report))
        running = self.report['running_query']
        for change in (dict(dense_query_hash='f' * 64), dict(running_query=dict(running, recipe_hash='f' * 64)),
                       dict(running_query=dict(running, recipe=dict(running['recipe'], precision='fp16')))):
            with self.subTest(change=change):
                self.assertFalse(probe.compatible(self.m, dict(self.report, **change)))
        with self.assertRaises(ValueError):
            probe.compatible(self.m, dict(self.report, schema_versions=[1]))
        changed = copy.deepcopy(self.m)
        changed['recipes']['lexical']['dimensions'] = float(changed['recipes']['lexical']['dimensions'])
        self.assertFalse(probe.compatible(changed, self.report))

    def test_compatibility_refuses_an_unparsed_wrong_shape(self):
        for report in (None, {}, without(self.report, 'version'), dict(self.report, lexical_recipes=[]),
                       dict(self.report, lexical_recipe=self.report['lexical_recipes'][0])):
            with self.subTest(report=report), self.assertRaises(ValueError):
                probe.compatible(self.m, report)

    def test_kind_dispatch_uses_the_requested_contract_only(self):
        legacy = verify.decode_report(LEGACY.read_bytes())
        self.assertTrue(LAW.compatible(self.m, self.report, supported=True))
        self.assertTrue(LAW.compatible(self.m, legacy))
        with self.assertRaises(ValueError):
            LAW.compatible(self.m, legacy, supported=True)
        with self.assertRaises(ValueError):
            LAW.compatible(self.m, self.report)
        with self.assertRaises(ValueError):
            FRAMEWORKS.compatible({}, self.report, supported=True)


class ProbeInvocationTest(LawFixture, unittest.TestCase):
    def tail(self, name='release-check'):
        args, _ = self.call(name)
        return args[args.index('server-image') + 1:]

    def test_current_describe_and_smoke_issue_the_legacy_invocation(self):
        self.responses['release-check'] = LEGACY.read_bytes()
        self.assertEqual(self.db.describe('server-image'), json.loads(LEGACY.read_bytes()))
        self.assertEqual(self.tail(), ['release-check'])
        self.calls.clear()
        self.responses['release-check'] = b'{}\n'
        self.db.smoke(self.row, 'server-image')
        self.assertEqual(self.tail(), ['release-check', '--database', self.name])

    def test_requested_describe_parses_version_2(self):
        self.responses['release-check'] = shared('law-supported.json')
        self.assertEqual(self.db.describe('server-image', supported=True), described())
        self.assertEqual(self.tail(), ['release-check', '--supported-recipes'])

    def test_requested_smoke_passes_projection_and_records_counts(self):
        report = json.loads(shared('law-supported-database.json'))
        value = report['changes_projection']
        self.row['manifest'] = dict(schema9(), rel=value['release'], previous=value['previous'],
                                    changes_projection=dict(version=value['version'], sha256=value['sha256']))
        self.responses['release-check'] = shared('law-supported-database.json')
        self.db.host.paths.log.parent.mkdir(parents=True)
        self.db.smoke(dict(self.row, mode='retained'), 'server-image', supported=True)
        self.assertEqual(self.tail(), ['release-check', '--supported-recipes', '--database', self.name,
                                       '--projection-version', '2', '--projection-sha256', value['sha256'],
                                       '--projection-release', value['release'], '--projection-previous', value['previous']])
        self.assertIn('document_added', self.db.host.paths.log.read_text())

    def test_requested_probe_never_falls_back_to_the_legacy_shape(self):
        for response in (LEGACY.read_bytes(), b'{}\n', canonical(without(described(), 'version'))):
            self.calls.clear()
            self.responses['release-check'] = response
            with self.subTest(response=response[:40]), self.assertRaises(ValueError):
                self.db.describe('server-image', supported=True)
            self.assertEqual([name for name in self.names() if name == 'release-check'], ['release-check'])
        self.calls.clear()
        self.responses['release-check'] = LEGACY.read_bytes()
        with self.assertRaises(ValueError):
            self.db.smoke(self.row, 'server-image', supported=True)

    def test_legacy_image_refusing_the_flag_blocks_without_a_legacy_retry(self):
        self.failures['release-check'] = CommandError('command failed', detail='podman run: exit 1',
                                                      safe='invalid release-check arguments')
        with self.assertRaises(CommandError):
            self.db.describe('server-image', supported=True)
        self.assertEqual([name for name in self.names() if name == 'release-check'], ['release-check'])
        self.assertIn('--supported-recipes', self.tail())

    def test_frameworks_cannot_request_version_2(self):
        self.db.kind = FRAMEWORKS
        with self.assertRaises(ValueError):
            self.db.describe('server-image', 'frameworks_20990101', supported=True)
        self.assertNotIn('release-check', self.names())


class OrdinaryActivationProbeTest(LawCase, unittest.TestCase):
    def test_activation_and_recovery_request_only_the_legacy_probe(self):
        self.baseline()
        self.assertTrue(self.run_phase())
        self.assertEqual(self.result()['status'], 'ok')
        self.assertTrue(self.db.describe.call_args_list)
        for call in self.db.describe.call_args_list:
            self.assertEqual((len(call.args), call.kwargs), (1, {}))


if __name__ == '__main__':
    unittest.main()
