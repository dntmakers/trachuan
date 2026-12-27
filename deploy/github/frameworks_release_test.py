from decimal import Decimal
import importlib
import json
import tempfile
import unittest
from pathlib import Path

from frameworks_test_support import (PREVIOUS, REL, SENTINEL, STEPS, VECTORS, bind, changes_bytes, combination_cases,
                                     combination_steps, digest, encoded, link_previous, object_bytes, rebind_build, state,
                                     state_four, write_objects)


class FrameworksReleaseChecksTest(unittest.TestCase):
    def setUp(self):
        self.module = importlib.import_module('frameworks_release')
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        self.value = state()

    def check(self, value=None, rel=REL):
        return self.module.validate_release(rel, write_objects(self.path / 'objects', value or self.value))

    def check_case_counts(self, records, token, field='accepted', entries=None):
        value = state()
        entries = entries or [dict(code='fw-alpha', version='1.0', accepted=1, rejected=0, unverified=0, out_of_release=0)]
        marker = 'TOKEN-MARKER'
        for record in ('build', 'report'):
            value[record]['case_counts'] = json.loads(json.dumps(entries))
        for record in records:
            if field is None:
                value[record]['case_counts'] = marker
            else:
                value[record]['case_counts'][0][field] = marker
        raw = object_bytes(bind(value))
        build = raw['build.json'].replace(encoded(marker), token.encode())
        report = raw['report.json'].replace(digest(raw['build.json']).encode(), digest(build).encode())
        paths = write_objects(self.path / 'objects', value)
        paths['build.json'].write_bytes(build)
        paths['report.json'].write_bytes(report.replace(encoded(marker), token.encode()))
        return self.module.validate_release(REL, paths)

    def test_case_count_numbers_the_go_reader_accepts(self):
        entries = [dict(code='fw-alpha', version='1.0', accepted=1, rejected=1, unverified=0, out_of_release=0)]
        for token in ('0', '-0', '9223372036854775807'):
            with self.subTest(token=token):
                self.check_case_counts(('build', 'report'), token, entries=entries)

    def test_case_count_numbers_the_go_reader_refuses(self):
        tokens = ('1e400', '9' * 309, '9223372036854775808', '-1', '1.0', '1e2', 'true', '"1"', 'null', '[]', '{}')
        for record in ('report', 'build'):
            for field in ('accepted', 'rejected', 'unverified', 'out_of_release'):
                for token in tokens:
                    with self.subTest(record=record, field=field, token=token[:24]), \
                            self.assertRaisesRegex(ValueError, f'invalid {record}.json case_counts'):
                        self.check_case_counts((record,), token, field)

    def test_case_count_text_fields_must_be_strings(self):
        for record in ('report', 'build'):
            for field in ('code', 'version'):
                for token in ('1', 'true', 'null', '[]', '{}', '"\\ud800"'):
                    with self.subTest(record=record, field=field, token=token), \
                            self.assertRaisesRegex(ValueError, f'invalid {record}.json case_counts'):
                        self.check_case_counts((record,), token, field)

    def test_case_count_shape_is_closed(self):
        entry = '{"code":"a","version":"1","accepted":1,"rejected":0,"unverified":0,"out_of_release":0'
        short = entry.replace(',"out_of_release":0', '')
        other = entry.replace('"code":"a"', '"code":"b"')
        tokens = ('null', '{}', '1', '"counts"', 'true', '[null]', '[[]]', '[1]', f'[{short}}}]', f'[{entry},"extra":0}}]',
                  f'[{entry.replace("accepted", "Accepted")}}}]', f'[{entry}}},{entry}}}]', f'[{other}}},{entry}}}]')
        for record in ('report', 'build'):
            for token in tokens:
                with self.subTest(record=record, token=token), \
                        self.assertRaisesRegex(ValueError, f'invalid {record}.json case_counts'):
                    self.check_case_counts((record,), token, None)
            with self.subTest(record=record, missing=True), \
                    self.assertRaisesRegex(ValueError, f'invalid {record}.json case_counts'):
                value = state()
                del value[record]['case_counts']
                self.check(bind(value))

    def check_entries(self, *keys, **counts):
        entries = [dict(dict(code=code, version=version, accepted=1, rejected=0, unverified=0, out_of_release=0), **counts)
                   for code, version in keys]
        value = state()
        for record in ('build', 'report'):
            value[record]['case_counts'] = entries
        return self.check(bind(value))

    def test_case_counts_are_ordered_by_code_then_version_code_points(self):
        for keys in ((('fw-alpha', '1'), ('fw-alpha', '2')), (('\ue000', '1'), ('\U00010000', '1')),
                     (('fw-alpha', '\ue000'), ('fw-alpha', '\U00010000'))):
            with self.subTest(keys=keys):
                self.check_entries(*keys)
                with self.assertRaisesRegex(ValueError, 'invalid report.json case_counts'):
                    self.check_entries(*reversed(keys))

    def test_case_count_entry_with_no_case_is_refused(self):
        with self.assertRaisesRegex(ValueError, 'invalid report.json case_counts'):
            self.check_entries(('fw-alpha', '1'), accepted=0)

    def test_keys_that_differ_only_by_letter_case_are_refused(self):
        cases = (('quality_pass', 'Quality_Pass', ()), ('case_counts', 'Case_Counts', ()), ('rel', 'REL', ()),
                 ('k', '\u212a', ('nested', 0)), ('s', '\u017f', ('nested', 0)), ('\u00e9', '\u00c9', ('nested', 0)),
                 ('accepted', 'Accepted', ('nested', 0, 'deeper')))
        for record in ('report', 'build'):
            for exact, alias, path in cases:
                for alias_first in (False, True):
                    with self.subTest(record=record, alias=alias, path=path, alias_first=alias_first):
                        value = state()
                        value[record]['nested'] = [dict(deeper={})]
                        value = bind(value)
                        paths = write_objects(self.path / 'objects', value)
                        document = json.loads(paths[record + '.json'].read_bytes())
                        target = document
                        for part in path:
                            target = target[part]
                        original = target.pop(exact, 1)
                        pairs = [(exact, original), (alias, original)]
                        target.update(dict(reversed(pairs) if alias_first else pairs))
                        data = json.dumps(document, ensure_ascii=False).encode()
                        paths[record + '.json'].write_bytes(data)
                        if record == 'build':
                            report = json.loads(paths['report.json'].read_bytes())
                            report['build_manifest_sha256'] = digest(data)
                            paths['report.json'].write_bytes(encoded(report))
                        with self.assertRaisesRegex(ValueError, f'{record}.json keys differ only by letter case'):
                            self.module.validate_release(REL, paths)

    def test_proof_mode_in_another_letter_case_is_refused(self):
        for key in ('Proof_Mode', 'PROOF_MODE', 'proof_mode'):
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, 'proof mode'):
                self.module.check_build_record({key: 'proof-retrieval-2'})

    def test_case_counts_must_match_the_build_manifest(self):
        with self.assertRaisesRegex(ValueError, 'case counts differ'):
            self.check_case_counts(('report',), '2')
        self.check(bind(self.value))

    def test_build_record_root_must_be_object(self):
        for value in ('proof_mode', ['proof_mode']):
            with self.subTest(value=value), self.assertRaisesRegex(ValueError, 'object'):
                self.module.check_build_record(value)

    def test_spelling_reader_refuses_top_level_proof_mode(self):
        from recipe_spelling import frameworks
        for marker in ('proof-retrieval-2', 'other', None):
            with self.subTest(marker=marker):
                value = state()
                value['build']['proof_mode'] = marker
                with self.assertRaisesRegex(ValueError, 'proof mode'):
                    frameworks(write_objects(self.path / 'objects', bind(value)))
        value = state()
        value['build']['extra'] = {'proof_mode': 'invented'}
        frameworks(write_objects(self.path / 'objects', bind(value)))
        frameworks(write_objects(self.path / 'objects', state()))

    def test_proof_mode_is_refused_only_at_top_level(self):
        for marker in ('proof-retrieval-2', 'other', None):
            with self.subTest(marker=marker):
                value = state()
                value['build']['proof_mode'] = marker
                with self.assertRaisesRegex(ValueError, 'proof mode'):
                    self.check(bind(value))
        value = state()
        value['build']['extra'] = {'proof_mode': 'invented'}
        self.check(bind(value))
        self.check(state())

    def test_release_refuses_rebound_invalid_step_recipe(self):
        value = state()
        cases = json.loads(VECTORS.read_text())['step_cases']
        for name, version in (('snapshot', 2), ('parse', 5), ('relate', 4), ('chunk', 1), ('embed', 1)):
            raw = next(case['recipe'] for case in cases if case['name'] == f'{name}/{version}/valid')
            value['row'][name + '_recipe'] = json.loads(raw)
        self.check(bind(value))
        value['row']['snapshot_recipe']['parameters']['public_floors'] = 'changed'
        with self.assertRaises(ValueError):
            self.check(bind(value))

    def test_valid_release_returns_bound_facts(self):
        facts = self.check()
        self.assertEqual(facts.dump_sha256, digest(self.value['dump']))
        self.assertEqual(facts.dump_size, len(self.value['dump']))
        self.assertEqual(facts.row['version_count'], 3)
        self.assertIs(type(facts.row['control_count']), int)
        self.assertIsNone(facts.report['previous'])
        self.assertEqual(facts.downstream, dict(version=1,
                                                identity_sha256=self.value['build']['downstream']['identity_sha256'],
                                                changes_sha256=self.value['build']['downstream']['changes_sha256']))
        self.assertEqual(facts.files, {name: (digest(data), len(data)) for name, data in object_bytes(self.value).items()})

    def test_four_pair_can_be_verified_but_is_not_signable(self):
        vectors = json.loads(VECTORS.read_text())['retrieval_four']
        value = state()
        draft = json.loads(vectors['draft_json'])
        measured = json.loads(vectors['measured_json']['valid'])
        value['build']['recipe']['version'] = 4
        value['build']['recipe']['parameters']['retrieval_recipe'] = draft
        value['build']['retrieval_recipe'] = measured
        value['row']['retrieval_recipe'] = measured
        value['build']['calibration_sha256'] = measured['abstention']['calibration_sha256']
        value['report']['calibration_sha256'] = measured['abstention']['calibration_sha256']
        value['report']['threshold'] = measured['abstention']['threshold']
        self.check(bind(value))
        with self.assertRaisesRegex(ValueError, 'not signable'):
            self.module.require_signable_retrieval(measured)

    def test_four_retrieval_shared_vectors(self):
        vectors = json.loads(VECTORS.read_text())['retrieval_four']
        self.module.check_retrieval(json.loads(vectors['draft_json'], parse_float=Decimal), 4, False)
        for name, raw in vectors['measured_json'].items():
            with self.subTest(name=name):
                recipe = json.loads(raw, parse_float=Decimal)
                if name == 'valid':
                    self.module.check_retrieval(recipe, 4, True)
                else:
                    with self.assertRaises(ValueError):
                        self.module.check_retrieval(recipe, 4, True)

    def test_four_calibration_hash_and_public_threshold_are_bound(self):
        for side, field, mismatch in [('build', 'calibration_sha256', 'b' * 64),
                                      ('report', 'calibration_sha256', 'b' * 64), ('report', 'threshold', 0.75)]:
            value = state_four()
            value[side][field] = mismatch
            with self.subTest(side=side, field=field), self.assertRaisesRegex(ValueError, 'calibration'):
                self.check(bind(value))

    def test_build_index_rejects_fractional_integer_spelling_equal_to_row(self):
        from frameworks_recipes import decode_floats, recipe_sha256
        case = next(case for case in json.loads(VECTORS.read_text())['number_cases'] if case['kind'] == 'index_pair')
        self.assertFalse(case['valid'])
        value = state()
        paths = write_objects(self.path / 'objects', value)
        raw = paths['build.json'].read_bytes()
        original = encoded(value['build']['recipe']['parameters']['dense_recipe'])
        self.assertEqual(raw.count(original), 1)
        raw = raw.replace(original, case['right'].encode(), 1)
        paths['build.json'].write_bytes(raw)
        report = json.loads(paths['report.json'].read_bytes())
        report['build_manifest_sha256'] = digest(raw)
        report['recipe_hashes']['build'] = recipe_sha256(decode_floats(raw)['recipe'])
        paths['report.json'].write_bytes(encoded(report))
        with self.assertRaisesRegex(ValueError, 'invalid frameworks recipe value: dense.dimensions'):
            self.module.validate_release(REL, paths)

    def test_go_matrix_matched_invalid_index_pairs_are_refused(self):
        from frameworks_recipes import decode_floats, recipe_sha256
        cases = json.loads(VECTORS.read_text())['recipe_matrix']
        for case in (case for case in cases if case['kind'].endswith('_pair')):
            with self.subTest(name=case['name']):
                value = state_four() if case['kind'] == 'retrieval_pair' and case['version'] == 4 else state()
                name = case['kind'].removesuffix('_pair') + '_recipe'
                paths = write_objects(self.path / 'objects', value)
                old = encoded(value['row'][name])
                for side in ('release.json', 'build.json'):
                    data = paths[side].read_bytes()
                    self.assertEqual(data.count(old), 1)
                    paths[side].write_bytes(data.replace(old, case['recipe'].encode()))
                report = json.loads(paths['report.json'].read_bytes())
                build_data = paths['build.json'].read_bytes()
                report['build_manifest_sha256'] = digest(build_data)
                report['recipe_hashes']['build'] = recipe_sha256(decode_floats(build_data)['recipe'])
                paths['report.json'].write_bytes(encoded(report))
                with self.assertRaisesRegex(ValueError, 'invalid frameworks recipe value|index recipe differs'):
                    self.module.validate_release(REL, paths)

    def test_four_rejects_changed_source_in_all_bound_recipes(self):
        value = state_four()
        value['build']['recipe']['parameters']['retrieval_recipe']['source']['release'] = 'vn/20990102'
        value['build']['retrieval_recipe']['source']['release'] = 'vn/20990102'
        value['row']['retrieval_recipe']['source']['release'] = 'vn/20990102'
        with self.assertRaises(ValueError):
            self.check(bind(value))

    def test_four_draft_thresholds_are_bootstrap_values(self):
        vectors = json.loads(VECTORS.read_text())['retrieval_four']
        for field in ('threshold', 'entitled_threshold'):
            draft = json.loads(vectors['draft_json'], parse_float=Decimal)
            draft['abstention'][field] = Decimal('0.75')
            with self.subTest(field=field), self.assertRaises(ValueError):
                self.module.check_retrieval(draft, 4, False)

    def test_four_draft_families_are_bound_to_measured(self):
        vectors = json.loads(VECTORS.read_text())['retrieval_four']
        draft = json.loads(vectors['draft_json'], parse_float=Decimal)
        measured = json.loads(vectors['measured_json']['valid'], parse_float=Decimal)
        draft['families'] = [['fw-other', 'fw-other']]
        with self.assertRaisesRegex(ValueError, 'families differ'):
            self.module.check_readable_pair({'version': 4}, draft, measured, measured)

    def test_four_refuses_threshold_that_rounds_in_go(self):
        vectors = json.loads(VECTORS.read_text())['retrieval_four']
        measured = json.loads(vectors['measured_json']['valid'], parse_float=Decimal)
        measured['abstention']['entitled_threshold'] = Decimal('0.75000000000000001')
        with self.assertRaises(ValueError):
            self.module.check_retrieval(measured, 4, True)

    def test_signable_retrieval_version_requires_integer(self):
        for version in (2.0, True, '2'):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, 'not signable'):
                self.module.require_signable_retrieval({'version': version})

    def test_only_production_recipe_pair_is_signable(self):
        self.check()
        for build, retrieval in [(3, 3), (2, 3), (3, 2), (1, 1), (4, 4), (2.0, 2), (2, 2.0)]:
            with self.subTest(build=build, retrieval=retrieval):
                value = state()
                value['build']['recipe']['version'] = build
                value['build']['recipe']['parameters']['retrieval_recipe']['version'] = retrieval
                value['build']['retrieval_recipe']['version'] = retrieval
                value['row']['retrieval_recipe']['version'] = retrieval
                with self.assertRaises(ValueError):
                    self.module.check_readable_pair(value['build']['recipe'],
                                                   value['build']['recipe']['parameters']['retrieval_recipe'],
                                                   value['build']['retrieval_recipe'], value['row']['retrieval_recipe'])

    def test_requires_every_recipe_version(self):
        for index in range(4):
            for invalid in [None, 3, 2.0, '2', True]:
                with self.subTest(index=index, invalid=invalid):
                    value = state()
                    recipe = value['build']['recipe']
                    source = (recipe, recipe['parameters']['retrieval_recipe'], value['build']['retrieval_recipe'],
                              value['row']['retrieval_recipe'])[index]
                    if invalid is None:
                        del source['version']
                    else:
                        source['version'] = invalid
                    with self.assertRaises(ValueError):
                        self.check(bind(value))

    def test_draft_must_be_complete_and_closed(self):
        for section in (None, 'rrf', 'abstention', 'source'):
            draft = self.value['build']['recipe']['parameters']['retrieval_recipe']
            for key in (*list(draft[section] if section else draft), 'extra'):
                with self.subTest(section=section, key=key):
                    value = state()
                    candidate = value['build']['recipe']['parameters']['retrieval_recipe']
                    target = candidate[section] if section else candidate
                    if key == 'extra':
                        target[key] = SENTINEL
                    else:
                        del target[key]
                    with self.assertRaises(ValueError):
                        self.check(bind(value))

    def test_draft_matches_fixed_ranking_and_measured_recipe(self):
        for section, field, invalid in (
                (None, 'dense_depth', 51), (None, 'lexical_depth', 50.0), (None, 'status', 'unknown'),
                ('rrf', 'k', 2 ** 63 - 1), ('rrf', 'k', 60.0), ('rrf', 'dense_weight', True),
                ('rrf', 'lexical_weight', 1), ('rrf', 'routed_lexical_weight', 0), ('source', 'recipe_version', 2),
                ('source', 'release', ''), ('source', 'calibration_sha256', 'invalid'),
                ('abstention', 'threshold', None), ('abstention', 'statistic', 'unknown'),
                ('abstention', 'status', 'unknown')):
            for side in ('draft', 'measured', 'both'):
                with self.subTest(section=section, field=field, side=side):
                    value = state()
                    draft = value['build']['recipe']['parameters']['retrieval_recipe']
                    targets = [] if side == 'measured' else [draft]
                    if side != 'draft':
                        targets.extend([value['build']['retrieval_recipe'], value['row']['retrieval_recipe']])
                    for recipe in targets:
                        (recipe[section] if section else recipe)[field] = invalid
                    with self.assertRaises(ValueError):
                        self.check(bind(value))

    def test_draft_and_measured_bind_the_same_source(self):
        value = state()
        value['build']['recipe']['parameters']['retrieval_recipe']['source']['release'] = 'vn/20990101'
        with self.assertRaisesRegex(ValueError, 'retrieval.source.release'):
            self.check(bind(value))

    def test_calibration_metadata_matches_the_measured_recipe(self):
        for side, field, mismatch in [('build', 'calibration_sha256', 'a' * 64),
                                      ('report', 'calibration_sha256', 'b' * 64), ('report', 'threshold', 0.51)]:
            for bad in (None, mismatch, False, 'missing'):
                with self.subTest(side=side, field=field, bad=bad):
                    value = state()
                    if bad == 'missing':
                        value[side].pop(field, None)
                    else:
                        value[side][field] = bad
                    with self.assertRaisesRegex(ValueError, 'calibration'):
                        self.check(bind(value))

    def test_report_threshold_is_compared_without_rounding(self):
        paths = write_objects(self.path / 'objects', self.value)
        report = paths['report.json']
        report.write_bytes(report.read_bytes().replace(b'"threshold": 0.5', b'"threshold": 0.50000000000000001'))
        with self.assertRaisesRegex(ValueError, 'calibration'):
            self.module.validate_release(REL, paths)

    def refuse(self, change, pattern):
        value = state()
        change(value)
        with self.assertRaisesRegex(ValueError, pattern):
            self.check(value)

    def test_refuses_each_listed_mismatch(self):
        changes = {
            'quality false': (lambda v: v['report'].update(quality_pass=False), '^report quality_pass must be true$'),
            'quality string': (lambda v: v['report'].update(quality_pass='true'), '^report quality_pass must be true$'),
            'quality missing': (lambda v: v['report'].pop('quality_pass'), '^report quality_pass must be true$'),
            'report dump hash': (lambda v: v['report'].update(dump_sha256='0' * 64), '^report dump hash differs from dump$'),
            'dump bytes': (lambda v: v.update(dump=b'other'), '^report dump hash differs from dump$'),
            'build dump hash': (lambda v: (v['build']['dump'].update(sha256='0' * 64), rebind_build(v)), '^build manifest dump hash differs from dump$'),
            'build dump missing': (lambda v: (v['build'].pop('dump'), rebind_build(v)), '^build manifest dump hash differs from dump$'),
            'build manifest hash': (lambda v: v['report'].update(build_manifest_sha256='0' * 64), '^report build manifest hash differs from build\\.json$'),
            'report rel': (lambda v: v['report'].update(rel='20990103'), '^release identity differs from request$'),
            'row rel': (lambda v: v['row'].update(rel='20990103'), '^release identity differs from request$'),
            'row kind': (lambda v: v['row'].update(kind='law'), '^release row is not a frameworks release$'),
            'build recipe': (lambda v: v['report']['recipe_hashes'].update(build='0' * 64), '^build recipe differs from report$'),
            'evaluate recipe': (lambda v: v['report']['recipe_hashes'].update(evaluate='0' * 64), '^evaluate recipe differs from report$'),
            'missing hashes': (lambda v: v['report'].pop('recipe_hashes'), '^missing recipe hashes$'),
        }
        for name, (change, pattern) in changes.items():
            with self.subTest(name=name):
                self.refuse(change, pattern)

    def test_refuses_each_step_recipe_difference_from_the_row(self):
        for step in STEPS:
            with self.subTest(step=step):
                self.refuse(lambda v: v['report']['recipe_hashes'].update({step: '0' * 64}), '^' + step + ' recipe differs from report$')
            with self.subTest(step=step, side='row'):
                self.refuse(lambda v: v['row'][step + '_recipe']['parameters'].update(changed=True), '^invalid frameworks ' + step + ' recipe$')
            with self.subTest(step=step, side='missing'):
                self.refuse(lambda v: v['row'].pop(step + '_recipe'), '^invalid frameworks ' + step + ' recipe$')

    def test_evaluate_recipe_hash_refuses_extra_decimal_digits(self):
        paths = write_objects(self.path / 'objects', self.value)
        path = paths['evaluate.json']
        original = path.read_bytes()
        self.assertIn(b'"limit": 8', original)
        path.write_bytes(original.replace(b'"limit": 8', b'"limit": 8.00000000000000001', 1))
        with self.assertRaises(ValueError):
            self.module.validate_release(REL, paths)

    def test_evaluate_recipe_version_requires_integer_spelling(self):
        paths = write_objects(self.path / 'objects', self.value)
        path = paths['evaluate.json']
        original = path.read_bytes()
        self.assertIn(b'"version": 1', original)
        path.write_bytes(original.replace(b'"version": 1', b'"version": 1.0', 1))
        with self.assertRaises(ValueError):
            self.module.validate_release(REL, paths)

    def test_evaluate_recipe_version_must_fit_go_int(self):
        paths = write_objects(self.path / 'objects', self.value)
        path = paths['evaluate.json']
        raw = path.read_bytes().replace(b'"version": 1', b'"version": 100000000000000000000', 1)
        path.write_bytes(raw)
        report = json.loads(paths['report.json'].read_bytes())
        from frameworks_recipes import decode_floats, recipe_sha256
        report['recipe_hashes']['evaluate'] = recipe_sha256(decode_floats(raw)['recipe'])
        paths['report.json'].write_bytes(encoded(report))
        with self.assertRaises(ValueError):
            self.module.validate_release(REL, paths)

    def test_evaluate_recipe_depth_is_bounded_before_hashing(self):
        value = state()
        nested = 0
        for _ in range(65):
            nested = [nested]
        value['evaluate']['recipe']['parameters']['extra'] = nested
        bind(value)
        with self.assertRaises(ValueError):
            self.check(value)

    def test_build_and_evaluate_recipes_bind_their_own_files(self):
        self.refuse(lambda v: v['evaluate']['recipe'].update(version=2), '^evaluate recipe differs from report$')
        value = state()
        value['build']['recipe']['parameters']['loader_version'] = 9
        rebind_build(value)
        with self.assertRaisesRegex(ValueError, '^build recipe differs from report$'):
            self.check(value)

    def test_row_matches_bound_build_fields(self):
        for field in ('schema_version', 'dense_recipe', 'lexical_recipe', 'retrieval_recipe'):
            for side in ('row', 'build', 'missing_row', 'missing_build'):
                with self.subTest(field=field, side=side):
                    value = state()
                    build = value['build'] if field == 'retrieval_recipe' else value['build']['recipe']['parameters']
                    target = value['row'] if side.endswith('row') else build
                    if side.startswith('missing'):
                        target.pop(field)
                    else:
                        target[field] = True if field == 'schema_version' else {'private': 'secret'}
                    bind(value)
                    with self.assertRaises(ValueError):
                        self.check(value)

    def test_schema_versions_are_closed_and_bound_to_their_ddl_digest(self):
        self.assertEqual(set(self.module.SCHEMA_SHA256), {2, 3})
        for version in (2, 3):
            facts = self.check(state(schema_version=version))
            self.assertEqual(facts.row['schema_version'], version)
        for version in (0, 1, 4, True, '2', 2.0, None):
            with self.subTest(version=version):
                value = state()
                value['row']['schema_version'] = version
                value['build']['recipe']['parameters']['schema_version'] = version
                bind(value)
                with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
                    self.check(value)

    def test_only_the_four_release_combinations_are_signed(self):
        for case in combination_cases():
            value = state()
            for name, recipe in combination_steps(case).items():
                value['row'][name + '_recipe'] = recipe
            value['row']['schema_version'] = case['schema']
            value['build']['recipe']['parameters'].update(schema_version=case['schema'],
                                                          schema_sha256=self.module.SCHEMA_SHA256.get(case['schema']))
            bind(value)
            with self.subTest(case=case['name']):
                if case['valid']:
                    self.assertEqual(self.check(value).row['schema_version'], case['schema'])
                else:
                    with self.assertRaises(ValueError):
                        self.check(value)

    def test_schema_three_needs_its_own_ddl_digest(self):
        value = state(schema_version=3)
        value['build']['recipe']['parameters']['schema_sha256'] = self.module.SCHEMA_SHA256[2]
        with self.assertRaisesRegex(ValueError, '^schema_sha256$'):
            self.check(bind(value))

    def test_build_recipe_schema_digest_must_be_the_applied_ddl(self):
        changes = {
            'schema 1 digest': lambda p: p.update(schema_sha256='fd1def7ada68f465bf4e319cd03dd0769f51613d1b8807d2d532ee5cd93fea15'),
            'unknown digest': lambda p: p.update(schema_sha256='0' * 64),
            'missing digest': lambda p: p.pop('schema_sha256'),
        }
        for name, change in changes.items():
            with self.subTest(name=name):
                value = state()
                change(value['build']['recipe']['parameters'])
                bind(value)
                with self.assertRaisesRegex(ValueError, '^schema_sha256$'):
                    self.check(value)
        value = state(schema_version=2)
        value['row']['schema_version'] = 1
        bind(value)
        with self.assertRaisesRegex(ValueError, '^schema_version$'):
            self.check(value)

    def test_build_schema_version_must_be_an_integer_like_the_row(self):
        value = state(schema_version=2)
        value['build']['recipe']['parameters']['schema_version'] = 2.0
        bind(value)
        with self.assertRaisesRegex(ValueError, '^unsupported frameworks schema version$'):
            self.check(value)

    def test_row_recipe_compares_large_integers_without_rounding(self):
        value = state()
        value['row']['dense_recipe']['dimensions'] = 9007199254740992
        value['build']['recipe']['parameters']['dense_recipe']['dimensions'] = 9007199254740993
        bind(value)
        self.assertFalse(self.module.same_json(9007199254740992, 9007199254740993))
        with self.assertRaises(ValueError):
            self.check(value)

    def test_previous_must_be_null_or_a_closed_reference(self):
        earlier = state(PREVIOUS)
        good = link_previous(state(), earlier)
        self.assertEqual(self.check(good).report['previous']['rel'], PREVIOUS)
        for previous, pattern in (
                ('20990101', '^invalid previous reference$'),
                ([], '^invalid previous reference$'),
                (dict(rel=PREVIOUS), '^invalid previous reference$'),
                (dict(rel='bad', report_sha256='b' * 64), '^invalid frameworks release$'),
                (dict(rel=PREVIOUS, report_sha256='B' * 64), '^invalid previous report hash$'),
                (dict(rel=PREVIOUS, report_sha256='b' * 64, extra=1), '^invalid previous reference$')):
            with self.subTest(previous=previous):
                self.refuse(lambda v: v['report'].update(previous=previous), pattern)
        self.refuse(lambda v: v['report'].pop('previous'), '^report previous reference missing$')

    def test_requested_release_must_match_and_be_valid(self):
        with self.assertRaisesRegex(ValueError, '^release identity differs from request$'):
            self.check(rel='20990103')
        with self.assertRaisesRegex(ValueError, '^invalid frameworks release$'):
            self.check(rel='../x')

    def test_unbound_json_numbers_keep_general_parser_rules(self):
        for name in ('report.json', 'build.json', 'evaluate.json', 'release.json'):
            paths = write_objects(self.path / 'objects', state())
            raw = paths[name].read_bytes()
            paths[name].write_bytes(raw[:-1] + b', "number_probe": 0e401}')
            with self.subTest(name=name):
                self.module.read_json(paths, name)

    def test_object_set_size_and_json_are_enforced(self):
        paths = write_objects(self.path / 'objects', self.value)
        for missing in tuple(paths):
            with self.subTest(missing=missing), self.assertRaisesRegex(ValueError, '^invalid frameworks object set$'):
                self.module.validate_release(REL, {name: path for name, path in paths.items() if name != missing})
        paths['report.json'].write_bytes(b'{"rel":')
        with self.assertRaises(json.JSONDecodeError):
            self.module.validate_release(REL, paths)
        paths['report.json'].write_bytes(b'')
        with self.assertRaisesRegex(ValueError, '^invalid object size: report\\.json$'):
            self.module.validate_release(REL, paths)
        fresh = write_objects(self.path / 'oversize-release', self.value)
        with fresh['release.json'].open('wb') as stream:
            stream.truncate(16 * 1024**2 + 1)
        with self.assertRaisesRegex(ValueError, '^invalid object size: release\\.json$'):
            self.module.validate_release(REL, fresh)
        for sidecar in ('identity.jsonl', 'changes.jsonl'):
            with self.subTest(oversize=sidecar):
                fresh = write_objects(self.path / ('oversize-' + sidecar), self.value)
                with fresh[sidecar].open('wb') as stream:
                    stream.truncate(64 * 1024**2 + 1)
                with self.assertRaisesRegex(ValueError, '^invalid object size: ' + sidecar.replace('.', '\\.') + '$'):
                    self.module.validate_release(REL, fresh)

    def test_locations_and_limits_match_the_design(self):
        self.assertEqual(self.module.BUCKET, 'trachuan-frameworks-releases')
        self.assertEqual(self.module.object_key('20990102_1', 'report.json'), 'frameworks/20990102_1/report.json')
        self.assertEqual(self.module.LIMITS, {'frameworks.dump': 16 * 1024**3, 'build.json': 16 * 1024**2,
                                              'evaluate.json': 16 * 1024**2, 'report.json': 16 * 1024**2,
                                              'identity.jsonl': 64 * 1024**2, 'changes.jsonl': 64 * 1024**2,
                                              'release.json': 16 * 1024**2})
        for rel in ('20990102', '20990102_1', '20990102_12'):
            self.module.release_id(rel)
        for rel, pattern in (
                ('2099010', '^invalid frameworks release$'),
                ('20990102_', '^invalid frameworks release$'),
                ('20990102_0', '^invalid frameworks release$'),
                ('20990102_01', '^invalid frameworks release$'),
                ('20990102_123', '^invalid frameworks release$'),
                ('20990230', r'^(day is out of range for month|day 30 must be in range 1\.\.28 for month 2 in year 2099)$'),
                ('00000101', r'^(year 0 is out of range|year must be in 1\.\.9999, not 0)$'),
                ('20990102\n', '^invalid frameworks release$'),
                ('x', '^invalid frameworks release$')):
            with self.subTest(rel=rel), self.assertRaisesRegex(ValueError, pattern):
                self.module.release_id(rel)

    def test_build_downstream_is_required_and_closed(self):
        earlier = state(PREVIOUS)
        good = link_previous(state(), earlier)
        facts = self.check(good)
        self.assertEqual(facts.downstream['version'], 1)
        self.assertEqual(facts.downstream_previous['rel'], PREVIOUS)
        changes = [
            (lambda b: b.pop('downstream'), '^invalid build downstream$'),
            (lambda b: b.update(downstream=None), '^invalid build downstream$'),
            (lambda b: b['downstream'].update(version=2), '^invalid build downstream version$'),
            (lambda b: b['downstream'].update(version=True), '^invalid build downstream version$'),
            (lambda b: b['downstream'].update(identity_sha256='E' * 64), '^invalid downstream identity hash$'),
            (lambda b: b['downstream'].update(changes_sha256='short'), '^invalid downstream changes hash$'),
            (lambda b: b['downstream'].update(extra=1), '^invalid build downstream$'),
            (lambda b: b['downstream'].pop('previous'), '^invalid build downstream$'),
            (lambda b: b['downstream'].update(previous='20990101'), '^invalid build downstream previous$'),
            (lambda b: b['downstream'].update(previous=dict(rel=PREVIOUS, manifest_sha256='1' * 64)), '^invalid build downstream previous$'),
            (lambda b: b['downstream'].update(previous=dict(rel='20990101_0', manifest_sha256='1' * 64, identity_sha256='2' * 64)), '^invalid frameworks release$'),
            (lambda b: b['downstream'].update(previous=dict(rel='20990230', manifest_sha256='1' * 64, identity_sha256='2' * 64)), r'^(day is out of range for month|day 30 must be in range 1\.\.28 for month 2 in year 2099)$'),
            (lambda b: b['downstream'].update(previous=dict(rel=PREVIOUS, manifest_sha256='A' * 64, identity_sha256='2' * 64)), '^invalid downstream previous manifest hash$'),
            (lambda b: b['downstream'].update(previous=dict(rel=PREVIOUS, manifest_sha256='1' * 64, identity_sha256='bad')), '^invalid downstream previous identity hash$'),
            (lambda b: b['downstream'].update(previous=dict(rel=PREVIOUS, manifest_sha256='1' * 64, identity_sha256='2' * 64, extra=1)), '^invalid build downstream previous$'),
        ]
        for index, (change, pattern) in enumerate(changes):
            value = state()
            change(value['build'])
            rebind_build(value)
            with self.subTest(index=index), self.assertRaisesRegex(ValueError, pattern):
                self.check(value)

    def test_sidecars_must_match_downstream_digests_and_contract(self):
        for field, target in (('identity_sha256', 'identity.jsonl'), ('changes_sha256', 'changes.jsonl')):
            with self.subTest(digest_mismatch=field):
                value = state()
                value['build']['downstream'][field] = '0' * 64
                rebind_build(value)
                with self.assertRaisesRegex(ValueError, '^' + target.replace('.', '\\.') + ' differs from build\\.json downstream$') as caught:
                    self.check(value)
                self.assertNotIn(SENTINEL, str(caught.exception))
        extra_version = ('{"access":"licensed","amends":null,"id":{"code":"fw-gamma","version":"1.0"},'
                         '"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,'
                         '"name":"Gamma ' + SENTINEL + '","ordinal":3,"publisher":"Synthetic","released":null,'
                         '"supersedes":null}\n').encode('utf-8')
        valid_id_mutated = state()
        valid_id_mutated['identity'] = valid_id_mutated['identity'] + extra_version
        with self.assertRaisesRegex(ValueError, '^identity\\.jsonl differs from build\\.json downstream$') as caught:
            self.check(valid_id_mutated)
        self.assertNotIn(SENTINEL, str(caught.exception))
        valid_ch_mutated = link_previous(state(), state(PREVIOUS))
        valid_ch_mutated['changes'] = changes_bytes(
            REL,
            previous=dict(rel=PREVIOUS, identity_sha256=valid_ch_mutated['build']['downstream']['previous']['identity_sha256']),
            records=(dict(kind='control_added', id=dict(code='fw-alpha', version='1.0', citation=SENTINEL)),))
        with self.assertRaisesRegex(ValueError, '^changes\\.jsonl differs from build\\.json downstream$') as caught:
            self.check(valid_ch_mutated)
        self.assertNotIn(SENTINEL, str(caught.exception))
        for key, label in (('identity', 'identity.jsonl'), ('changes', 'changes.jsonl')):
            with self.subTest(mutated=key):
                value = state()
                value[key] = value[key] + b'{"kind":"other"}\n'
                pattern = '^unknown identity\\.jsonl record kind$' if key == 'identity' else '^baseline changes\\.jsonl must have zero records$'
                with self.assertRaisesRegex(ValueError, pattern) as caught:
                    self.check(value)
                self.assertNotIn(SENTINEL, str(caught.exception))
            with self.subTest(invalid_bound=key):
                value = state()
                value[key] = b'{"extra":"' + SENTINEL.encode() + b'","kind":"header"}\n'
                bind(value)
                with self.assertRaisesRegex(ValueError, '^invalid ' + label.replace('.', '\\.') + ' header fields$') as caught:
                    self.check(value)
                self.assertNotIn(SENTINEL, str(caught.exception))

    def test_predecessor_bindings_must_agree_across_report_build_and_changes(self):
        earlier = state(PREVIOUS)
        def make(base, mutate):
            mutate(base)
            return base
        cases = {
            'unexpected build previous on bootstrap': (
                lambda: make(state(), lambda v: (v['build']['downstream'].update(previous=dict(rel=PREVIOUS, manifest_sha256='1' * 64, identity_sha256='2' * 64)), rebind_build(v))),
                '^unexpected downstream previous reference$'),
            'unexpected changes previous on bootstrap': (
                lambda: make(state(), lambda v: (v.update(changes=changes_bytes(REL, previous=dict(rel=PREVIOUS, identity_sha256='2' * 64))), bind(v))),
                '^changes\\.jsonl bootstrap binding differs from report$'),
            'previous rel equals current': (
                lambda: make(link_previous(state(), earlier), lambda v: (v['report']['previous'].update(rel=REL), v['build']['downstream']['previous'].update(rel=REL), rebind_build(v))),
                '^report previous release equals release$'),
            'missing build previous': (
                lambda: make(link_previous(state(), earlier), lambda v: (v['build']['downstream'].update(previous=None), rebind_build(v))),
                '^missing downstream previous reference$'),
            'missing report previous': (
                lambda: make(link_previous(state(), earlier), lambda v: v['report'].update(previous=None)),
                '^unexpected downstream previous reference$'),
            'previous rel differs build vs report': (
                lambda: make(link_previous(state(), earlier), lambda v: (v['build']['downstream']['previous'].update(rel='20981231'), rebind_build(v))),
                '^downstream previous release differs from report$'),
            'changes baseline with report previous': (
                lambda: make(link_previous(state(), earlier), lambda v: (v.update(changes=changes_bytes(REL)), bind(v))),
                '^changes\\.jsonl previous binding missing$'),
            'changes previous rel mismatch': (
                lambda: make(link_previous(state(), earlier), lambda v: (v.update(changes=changes_bytes(REL, previous=dict(rel='20981231', identity_sha256=digest(earlier['identity'])))), bind(v))),
                '^changes\\.jsonl previous release differs from build\\.json$'),
            'changes previous identity hash mismatch': (
                lambda: make(link_previous(state(), earlier), lambda v: (v.update(changes=changes_bytes(REL, previous=dict(rel=PREVIOUS, identity_sha256='0' * 64))), bind(v))),
                '^changes\\.jsonl previous identity hash differs from build\\.json$'),
        }
        for name, (factory, pattern) in cases.items():
            with self.subTest(name=name):
                with self.assertRaisesRegex(ValueError, pattern) as caught:
                    self.check(factory())
                self.assertNotIn(SENTINEL, str(caught.exception))


if __name__ == '__main__':
    unittest.main()
