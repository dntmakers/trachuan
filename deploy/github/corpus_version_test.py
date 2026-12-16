import copy
from pathlib import Path
import tempfile
import unittest

from corpus_comparison import compatible, versions
from corpus_comparison_test import reports
from corpus_fixture_history import REPOSITORY, FixtureHistory
from corpus_manifest import validate_report
from corpus_revision_support import (CANDIDATE_MRR, CANDIDATE_REL, CURRENT_CASES, CURRENT_RANKS, PREVIOUS_REL,
                                     base_revision_records, build_report, encode, history_for, link_period, revision_pair,
                                     set_records)
from corpus_test_support import recipe_fixture


class VersionThreeTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        self.repositories = 0

    def validate(self, candidate, previous, *fixtures):
        self.repositories += 1
        history = history_for(self.path / str(self.repositories), *fixtures)
        validate_report(candidate, 'vn', candidate['rel'], previous_report=previous,
                        release_row=recipe_fixture(candidate['retrieval_recipe'])[0], history=history)

    def test_report_recipe_shape_matrix(self):
        import json
        from corpus_manifest_schema import decode_report
        fixture = encode(CURRENT_CASES)
        history = history_for(self.path / 'matrix', fixture)
        shapes = ('omitted', 'full', 'without_tail', 'missing_dense', 'minimal', 'empty', 'null', 'unknown',
                  'without_tail_unknown', 'without_tail_missing_dense', 'without_tail_missing_ann',
                  'without_tail_recipe1', 'without_tail_recipe2', 'without_tail_recipe3',
                  'without_tail_recipe4', 'without_tail_recipe5', 'recipe1', 'recipe2', 'recipe3', 'recipe4', 'recipe5')
        for version in range(1, 6):
            if version <= 2:
                _, baseline = reports()
                if version == 1:
                    baseline.update(version=1, scorer='agent-eval/4')
            else:
                baseline = build_report(version, CANDIDATE_REL, fixture, CURRENT_RANKS)
            for shape in shapes:
                with self.subTest(version=version, shape=shape):
                    report = copy.deepcopy(baseline)
                    recipe = report['retrieval_recipe']
                    if shape == 'omitted':
                        del report['retrieval_recipe']
                    elif shape == 'without_tail':
                        del recipe['non_current_tail']
                    elif shape.startswith('without_tail_'):
                        del recipe['non_current_tail']
                        case = shape.removeprefix('without_tail_')
                        if case == 'unknown':
                            recipe['extra'] = 1
                        elif case == 'missing_dense':
                            del recipe['dense_depth']
                        elif case == 'missing_ann':
                            del recipe['ann']['pool_min']
                        else:
                            recipe['version'] = int(case[-1])
                            if recipe['version'] >= 3:
                                recipe['sibling_merge'] = 'article-clauses/1'
                            else:
                                recipe.pop('sibling_merge', None)
                            recipe['query_gate'] = 'vn-restore/1' if recipe['version'] >= 4 else 'vn-marks/1'
                            recipe['routing'] = 'vn-number/2' if recipe['version'] >= 5 else 'vn-number/1'
                    elif shape == 'missing_dense':
                        del recipe['dense_depth']
                    elif shape == 'minimal':
                        report['retrieval_recipe'] = {'version': 2, 'abstention': {'status': 'provisional-old-product'}}
                    elif shape == 'empty':
                        report['retrieval_recipe'] = {}
                    elif shape == 'null':
                        report['retrieval_recipe'] = None
                    elif shape == 'unknown':
                        recipe['extra'] = 1
                    elif shape.startswith('recipe'):
                        recipe['version'] = int(shape[-1])
                        if recipe['version'] >= 3:
                            recipe['sibling_merge'] = 'article-clauses/1'
                        else:
                            recipe.pop('sibling_merge', None)
                        recipe['query_gate'] = 'vn-restore/1' if recipe['version'] >= 4 else 'vn-marks/1'
                        recipe['routing'] = 'vn-number/2' if recipe['version'] >= 5 else 'vn-number/1'
                    selected = report.get('retrieval_recipe')
                    if version >= 2 and isinstance(selected, dict):
                        row, report['recipes'] = recipe_fixture(selected)
                    else:
                        row = recipe_fixture()[0]
                    accepted = (shape == 'omitted' if version == 1 else
                                shape in (('full', 'recipe2', 'recipe3') if version < 5 else ('full', 'recipe4')))
                    def validate():
                        decoded = decode_report(json.dumps(report).encode())
                        validate_report(decoded, 'vn', decoded['rel'], release_row=row, history=history)
                    if accepted:
                        validate()
                    else:
                        with self.assertRaises(ValueError):
                            validate()

    def test_report_versions_branch_matrix(self):
        scorers = {1: ('agent-eval/1', 'agent-eval/2', 'agent-eval/3', 'agent-eval/4'),
                   2: ('agent-eval/5',), 3: ('agent-eval/6',), 4: ('agent-eval/6',), 5: ('agent-eval/6',)}
        cases = []
        def report(version, recipe_version=None, scorer=None):
            recipe = copy.deepcopy(recipe_fixture()[0]['retrieval_recipe'])
            recipe['version'] = recipe_version if recipe_version is not None else (4 if version == 5 else 3)
            if recipe['version'] == 4:
                recipe['query_gate'] = 'vn-restore/1'
            return {'version': version, 'scorer': scorer if scorer is not None else scorers.get(version, ('invalid',))[0],
                    'retrieval_recipe': recipe}
        for version in (0, 6):
            cases.append((f'outside-{version}', report(version), False))
        for name, value in (('float', 2.0), ('bool', True), ('string', '2'), ('null', None)):
            invalid = report(2)
            invalid['version'] = value
            cases.append((f'version-{name}', invalid, False))
        missing = report(2)
        del missing['version']
        cases.append(('version-missing', missing, False))
        for version, allowed in scorers.items():
            for scorer in allowed:
                cases.append((f'v{version}-scorer-{scorer}', report(version, scorer=scorer), True))
            cases.append((f'v{version}-wrong-scorer', report(version, scorer='unsupported'), False))
            missing = report(version)
            del missing['scorer']
            cases.append((f'v{version}-scorer-missing', missing, False))
            null = report(version)
            null['scorer'] = None
            cases.append((f'v{version}-scorer-null', null, False))
        for version in range(2, 6):
            base = report(version)
            cases.extend(((f'v{version}-recipe-missing', {key: value for key, value in base.items() if key != 'retrieval_recipe'}, False),
                          (f'v{version}-recipe-not-object', base | {'retrieval_recipe': []}, False)))
            recipe = copy.deepcopy(base['retrieval_recipe'])
            recipe.pop('abstention')
            cases.append((f'v{version}-abstention-missing', base | {'retrieval_recipe': recipe}, False))
            recipe = copy.deepcopy(base['retrieval_recipe'])
            recipe['abstention'] = []
            cases.append((f'v{version}-abstention-not-object', base | {'retrieval_recipe': recipe}, False))
            for status in ('unsupported', 'provisional-old-product', 'old-product+development'):
                recipe = copy.deepcopy(base['retrieval_recipe'])
                recipe['abstention']['status'] = status
                cases.append((f'v{version}-status-{status}', base | {'retrieval_recipe': recipe}, status != 'unsupported'))
            recipe = copy.deepcopy(base['retrieval_recipe'])
            del recipe['abstention']['status']
            cases.append((f'v{version}-status-missing', base | {'retrieval_recipe': recipe}, False))
            recipe = copy.deepcopy(base['retrieval_recipe'])
            recipe['abstention']['status'] = None
            cases.append((f'v{version}-status-null', base | {'retrieval_recipe': recipe}, False))
            for name, value in (('float', 2.0), ('bool', True), ('string', '2'), ('null', None)):
                recipe = copy.deepcopy(base['retrieval_recipe'])
                recipe['version'] = value
                cases.append((f'v{version}-recipe-version-{name}', base | {'retrieval_recipe': recipe}, False))
            recipe = copy.deepcopy(base['retrieval_recipe'])
            del recipe['version']
            cases.append((f'v{version}-recipe-version-missing', base | {'retrieval_recipe': recipe}, False))
            for recipe_version in (1, 2, 3, 4, 5):
                accepted = recipe_version in ((2, 3) if version < 5 else (4,))
                cases.append((f'v{version}-recipe-version-{recipe_version}', report(version, recipe_version), accepted))
        good = report(5, 4)
        bad = copy.deepcopy(good)
        bad['retrieval_recipe']['query_gate'] = 'vn-marks/1'
        cases.extend((('v5-recipe4-gate-invalid', bad, False), ('v5-recipe4-gate-valid', good, True)))
        for name, value, accepted in cases:
            with self.subTest(name=name):
                if accepted:
                    versions(value)
                else:
                    with self.assertRaises(ValueError):
                        versions(value)

    def test_version_three_needs_scorer_six_and_the_full_recipe(self):
        _, candidate, _, _ = revision_pair()
        versions(candidate)
        versions(candidate | dict(version=4, scorer='agent-eval/6'))
        for version, scorer in ((3, 'agent-eval/5'), (2, 'agent-eval/6'), (4, 'agent-eval/5')):
            with self.subTest(version=version, scorer=scorer), self.assertRaises(ValueError):
                versions(candidate | dict(version=version, scorer=scorer))
        with self.assertRaisesRegex(ValueError, 'version 3 requires the full retrieval recipe'):
            versions({key: value for key, value in candidate.items() if key != 'retrieval_recipe'})

    def test_report_abstention_status_is_a_closed_set(self):
        _, candidate, _, _ = revision_pair()
        for status, accepted in (('provisional-old-product', True), ('old-product+development', True),
                                 ('', False), ('other', False), ('PROVISIONAL-OLD-PRODUCT', False),
                                 ('Old-Product+Development', False), (' old-product+development', False),
                                 ('old-product+development\n', False), ('old-product development', False), (None, False)):
            recipe = dict(candidate['retrieval_recipe'], abstention=dict(candidate['retrieval_recipe']['abstention'], status=status))
            with self.subTest(status=status):
                if accepted:
                    versions(candidate | dict(retrieval_recipe=recipe))
                else:
                    with self.assertRaisesRegex(ValueError, 'abstention status'):
                        versions(candidate | dict(retrieval_recipe=recipe))
        recipe = dict(candidate['retrieval_recipe'], abstention={key: value for key, value in candidate['retrieval_recipe']['abstention'].items() if key != 'status'})
        with self.assertRaisesRegex(ValueError, 'abstention status'):
            versions(candidate | dict(retrieval_recipe=recipe))

    def test_version_four_fixture_builder_includes_empty_warning_gate(self):
        fixture = encode(CURRENT_CASES)
        report = build_report(4, CANDIDATE_REL, fixture, CURRENT_RANKS)
        self.assertEqual(report['version'], 4)
        self.assertEqual(report['scorer'], 'agent-eval/6')
        self.assertEqual(report['warning_cases'], [])
        self.assertEqual(report['not_run']['warning_cases'], 'not_run')

    def test_scorer_pairs(self):
        self.assertTrue(compatible('agent-eval/5', 'agent-eval/6'))
        self.assertTrue(compatible('agent-eval/6', 'agent-eval/5'))
        self.assertTrue(compatible('agent-eval/4', 'agent-eval/5'))
        for pair in (('agent-eval/4', 'agent-eval/6'), ('agent-eval/3', 'agent-eval/6'), ('agent-eval/3', 'agent-eval/5')):
            with self.subTest(pair=pair):
                self.assertFalse(compatible(*pair))

    def test_version_three_refuses_an_incompatible_previous_scorer(self):
        previous, candidate, before, after = revision_pair()
        base_revision_records(candidate)
        self.validate(candidate, previous, before, after)
        previous.update(version=1, scorer='agent-eval/4')
        with self.assertRaisesRegex(ValueError, 'incompatible previous scorer'):
            self.validate(candidate, previous, before, after)

    def test_version_three_cannot_downgrade_to_two(self):
        fixture = encode(CURRENT_CASES)
        previous = build_report(3, PREVIOUS_REL, fixture, CURRENT_RANKS)
        candidate = build_report(3, CANDIDATE_REL, fixture, CURRENT_RANKS)
        link_period(candidate, previous)
        self.validate(candidate, previous, fixture)
        _, older = reports()
        self.assertEqual((older['version'], older['rel'], older['previous_diff']['previous']['rel']), (2, CANDIDATE_REL, PREVIOUS_REL))
        with self.assertRaisesRegex(ValueError, 'downgrade from 3 to 2'):
            self.validate(older, previous, fixture)

    def test_historical_policy_is_refused_in_the_candidate_and_the_previous_report(self):
        previous, candidate, before, after = revision_pair()
        base_revision_records(candidate)
        for target, place in ((candidate, 'top'), (candidate, 'record'), (candidate, 'recipe'), (previous, 'top'),
                              (previous, 'record')):
            for value, allowed in ((None, True), ('agent', False), ('', False), (False, False)):
                with self.subTest(target=target['rel'], place=place, value=value):
                    report = copy.deepcopy(target)
                    holder = dict(top=report, record=report['cohorts']['development']['non_regression'][0],
                                  recipe=report['retrieval_recipe'])[place]
                    holder['historical_policy'] = value
                    report['recipes']['retrieval'] = recipe_fixture(report['retrieval_recipe'])[1]['retrieval']
                    pair = (report, previous) if target is candidate else (candidate, report)
                    if place == 'recipe' and allowed:
                        continue
                    if allowed:
                        self.validate(*pair, before, after)
                    else:
                        message = 'invalid report retrieval recipe' if place == 'recipe' else 'historical_policy|research override'
                        with self.assertRaisesRegex(ValueError, message):
                            self.validate(*pair, before, after)

    def test_records_carry_only_their_own_comparison_fields(self):
        mutations = [('old_product', 'recall', dict(revision=dict(cases=1, value=1., revised=[]))),
                     ('old_product', 'recall', dict(numerator=1)),
                     ('development', 'abstention_balanced_accuracy', dict(high_water=1.)),
                     ('development', 'abstention_balanced_accuracy', dict(revision=dict(cases=1, value=1., revised=[]))),
                     ('development', 'recall', dict(losses=[]))]
        for index, (cohort, name, fields) in enumerate(mutations):
            with self.subTest(cohort=cohort, name=name, fields=list(fields)):
                _, candidate, _, after = revision_pair()
                base_revision_records(candidate)
                for record in candidate['cohorts'][cohort]['non_regression']:
                    if record['name'] == name:
                        record.update(fields)
                candidate['non_regression'] = copy.deepcopy(candidate['cohorts']['old_product']['non_regression'])
                with self.assertRaisesRegex(ValueError, 'fields of another comparison'):
                    validate_report(candidate, 'vn', CANDIDATE_REL, release_row=recipe_fixture()[0],
                                    history=history_for(self.path / f'fields-{index}', after))

    def same_fixture_pair(self):
        fixture = encode(CURRENT_CASES)
        previous = build_report(3, PREVIOUS_REL, fixture, CURRENT_RANKS)
        candidate = build_report(3, CANDIDATE_REL, fixture, CURRENT_RANKS)
        link_period(candidate, previous)
        return previous, candidate, fixture

    def test_unrevised_record_cannot_carry_revision_fields(self):
        for name, fields in (('mrr', dict(revision=dict(cases=4, value=1., revised=[]))),
                             ('recall', dict(numerator=4, denominator=4, previous_numerator=4, previous_denominator=4))):
            with self.subTest(name=name):
                previous, candidate, fixture = self.same_fixture_pair()
                set_records(candidate, 'development', name, **fields)
                with self.assertRaisesRegex(ValueError, 'revision fields without'):
                    self.validate(candidate, previous, fixture)

    def test_unrevised_watermark_does_not_cross_a_recipe_change(self):
        previous, candidate, fixture = self.same_fixture_pair()
        set_records(previous, 'development', 'mrr', high_water=CANDIDATE_MRR + .002)
        candidate['retrieval_recipe']['version'] = 2
        candidate['retrieval_recipe'].pop('sibling_merge')
        candidate['recipes']['retrieval'] = recipe_fixture(candidate['retrieval_recipe'])[1]['retrieval']
        for cohort in ('old_product', 'development'):
            set_records(candidate, cohort, 'mrr', tolerance=0)
        self.validate(candidate, previous, fixture)
        set_records(candidate, 'development', 'mrr', high_water=CANDIDATE_MRR + .002)
        with self.assertRaisesRegex(ValueError, 'MRR tolerance fields differ'):
            self.validate(candidate, previous, fixture)

    def test_previous_revision_must_have_the_evaluator_shape(self):
        valid = dict(cases=1, value=.7, revised=[dict(case_id='x', reason='added')])
        for revision in (None, [], dict(valid, cases='1'), dict(valid, cases=None), {k: v for k, v in valid.items() if k != 'value'},
                         dict(valid, value='0.7'), dict(valid, revised=None), dict(valid, revised=[dict(case_id='', reason='added')]),
                         dict(valid, revised=[dict(case_id='x', reason='moved')]), dict(valid, revised=['x'])):
            with self.subTest(revision=revision):
                previous, candidate, fixture = self.same_fixture_pair()
                set_records(previous, 'development', 'mrr', high_water=CANDIDATE_MRR + .002, revision=revision)
                with self.assertRaisesRegex(ValueError, 'invalid previous revis'):
                    self.validate(candidate, previous, fixture)
        previous, candidate, fixture = self.same_fixture_pair()
        set_records(previous, 'development', 'mrr', high_water=CANDIDATE_MRR + .002, revision=dict(valid, value=None))
        set_records(candidate, 'development', 'mrr', high_water=CANDIDATE_MRR)
        self.validate(candidate, previous, fixture)

    def test_version_three_record_checks_run_without_a_previous_report(self):
        mutations = [('retrieval recipe object differs', lambda r: r['retrieval_recipe'].update(dense_depth=60)),
                     ('missing MRR tolerance fields', lambda r: set_records(r, 'development', 'mrr', losses=None)),
                     ('missing or non-finite comparison value', lambda r: set_records(r, 'old_product', 'mrr', high_water=None))]
        for message, mutate in mutations:
            with self.subTest(message=message):
                _, candidate, fixture = self.same_fixture_pair()
                row = recipe_fixture(candidate['retrieval_recipe'])[0]
                mutate(candidate)
                with self.assertRaisesRegex(ValueError, message):
                    validate_report(candidate, 'vn', CANDIDATE_REL, release_row=row,
                                    history=history_for(self.path / message.replace(' ', '-'), fixture))

    def test_default_history_reads_the_checkout_that_holds_the_scripts(self):
        self.assertEqual(REPOSITORY, Path(__file__).resolve().parents[2])
        self.assertEqual(FixtureHistory().root, REPOSITORY)


if __name__ == '__main__':
    unittest.main()
