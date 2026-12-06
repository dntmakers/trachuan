import argparse
from collections import namedtuple
from datetime import date
import hashlib
import os
from pathlib import Path
import re

from manifest import canonical, positive, require_match
from repositories import require_listed, workflow
from signing import strict_json, unique_object
from corpus_build_schema import SUPPORTED_SCHEMA_VERSIONS, validate_gap_contract, verified_knowledge_report, verified_schema
from corpus_cohorts import cohort_counts
from corpus_heading_review import heading_review, validate_heading_review
from corpus_comparison import check_mrr_fields, finite_values, validate_comparisons, versions
from corpus_evidence import RUN_FIELDS, SIDECARS, validate_evidence_field, validate_sidecars
from corpus_gap_policy import refuse_unsupported_gap_policy
from corpus_fixture_history import FixtureHistory
from corpus_floors import check_floors
from corpus_old_product import check_rejection_records
from corpus_period import check_partition, check_period, check_record_fields, no_historical_policy
from corpus_projection import VERSION as PROJECTION_VERSION
from corpus_report_contract import check_comparisons, no_research_override, non_regression_contract
from corpus_revision import validate_version_three
from corpus_rules import DECISION_FIELDS, has_decision, older_shape_allowed, require_status_country
from corpus_warning import validate_authorized


def decode(data, max_depth=None):
    return strict_json(data, max_depth=max_depth)


def sha256(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def identity(country, rel):
    require_match(r'[a-z]{2}', country, 'country')
    require_match(r'[0-9]{8}_[0-9]+', rel, 'rel')


def release_files(row, include_build=False, include_knowledge_report=False):
    names = ('corpus.dump', 'MANIFEST.sha256', 'report.json', 'release.json')
    if row['schema_version'] >= 8 or include_build:
        names += ('build.json',)
    if include_knowledge_report:
        names += ('knowledge-report.json',)
    return names + SIDECARS if has_decision(row['run']) else names


def validate_report(report, country, rel, previous_report=None, release_row=None, history=None):
    if not isinstance(report, dict):
        raise ValueError('invalid report')
    versions(report)
    finite_values(report)
    if report.get('country') != country or report.get('rel') != rel:
        raise ValueError('report identity differs from inputs')
    if report.get('status') != 'complete' or report.get('quality_pass') is not True or report.get('release_eligible') is not False:
        raise ValueError('report must have completed quality checks and release_eligible false')
    if release_row is not None:
        validate_recipes(release_row, report)
    scanned = report
    if report['version'] >= 2 and release_row is not None:
        scanned = {key: value for key, value in report.items() if key != 'retrieval_recipe'}
    no_research_override(scanned)
    if report['version'] >= 3:
        no_historical_policy(report)
    diff = report.get('previous_diff')
    if not isinstance(diff, dict) or 'reason' in diff or not isinstance(diff.get('previous'), dict):
        raise ValueError('report must compare a previous release')
    previous = diff['previous']
    if previous.get('country') != country:
        raise ValueError('previous country differs from inputs')
    require_match(r'[0-9]{8}(?:_[0-9]+)?', previous.get('rel'), 'previous rel')
    require_match(r'[0-9a-f]{64}', previous.get('report_sha256'), 'previous report hash')
    contract = non_regression_contract()
    if report['version'] < 3:
        del contract['development_period']
    check_comparisons(report.get('non_regression'), contract['old_product'])
    cohorts = report.get('cohorts')
    if not isinstance(cohorts, dict) or set(cohorts) != set(contract):
        raise ValueError('missing report cohorts')
    cohort_counts(report)
    for name, cohort in cohorts.items():
        if not isinstance(cohort, dict) or type(cohort.get('case_count')) is not int or cohort['case_count'] < 0:
            raise ValueError('invalid cohort')
        if cohort['case_count'] > 0:
            check_comparisons(cohort.get('non_regression', []), contract[name])
    if report['version'] >= 2:
        for records in [report['non_regression'], *(cohort.get('non_regression', []) for cohort in cohorts.values() if cohort['case_count'] > 0)]:
            for record in records:
                if record.get('name') == 'mrr' and record.get('gating'):
                    check_mrr_fields(record)
    if report['non_regression'] != cohorts['old_product'].get('non_regression'):
        raise ValueError('top-level non_regression differs from old_product')
    if report['version'] >= 3:
        history = history or FixtureHistory()
        check_record_fields(report)
        check_period(report)
        fixture = check_partition(report, history)
    elif report['version'] == 2:
        check_rejection_records(report['rejections'])
        check_floors(report)
    rejections = report['rejections']
    if report['version'] < 5 and (len(rejections) != 3 or any(row.get('passed') is not True for row in rejections)):
        raise ValueError('rejection records do not pass the quality gate')
    if previous_report is not None:
        if previous_report.get('country') != country or previous_report.get('rel') != previous['rel']:
            raise ValueError('previous report identity differs from inputs')
        if report['version'] >= 3:
            validate_version_three(report, previous_report, history, fixture)
        else:
            validate_comparisons(report, previous_report)


def validate_recipes(row, report):
    dense = row.get('dense_recipe')
    if not isinstance(dense, dict):
        raise ValueError('invalid dense recipe')
    positive(dense.get('dimensions'), 'dense dimensions')
    if type(dense.get('version')) is not int or dense['version'] != 1 or not isinstance(dense.get('model'), str) or not dense['model']:
        raise ValueError('invalid dense recipe version or model')
    objects = dict(query=dense.get('query'), document=dense.get('document'),
                   chunk=row.get('chunk_recipe'), lexical=row.get('lexical_recipe'),
                   retrieval=row.get('retrieval_recipe'))
    if report['version'] >= 2 and canonical(report.get('retrieval_recipe')) != canonical(objects['retrieval']):
        raise ValueError('report retrieval recipe object differs from release row')
    inputs, hashes = row.get('recipe_hash_inputs'), report.get('recipes')
    if not isinstance(inputs, dict) or set(inputs) != set(objects) or not isinstance(hashes, dict) or set(hashes) != set(objects):
        raise ValueError('missing recipe hash inputs')
    for name, obj in objects.items():
        raw = inputs[name]
        if not isinstance(obj, dict) or not isinstance(raw, str) or canonical(decode(raw)) != canonical(obj):
            raise ValueError(f'{name} recipe differs from hash input')
        digest = hashlib.sha256(raw.encode()).hexdigest()
        if digest != hashes.get(name):
            raise ValueError(f'{name} recipe differs from report')
        if name in {'query', 'document'} and dense.get(name + '_hash') != digest:
            raise ValueError(f'{name} recipe hash differs from release row')
        if name in {'query', 'document'} and (obj.get('model') != dense['model'] or obj.get('dimensions') != dense['dimensions']):
            raise ValueError(f'{name} recipe model or dimensions differ from dense recipe')


def extensions(value):
    if not isinstance(value, dict) or set(value) != {'vector', 'ltree'}:
        raise ValueError('expected exactly vector and ltree extensions')
    if any(not isinstance(version, str) or not version for version in value.values()):
        raise ValueError('invalid extension version')


def validate_selected_report(row, report, report_bytes, signing):
    run = row['run']
    if not has_decision(run):
        if not older_shape_allowed(row['country'], row['rel'], signing):
            raise ValueError('release run has no selected report decision')
        return
    if not all(field in run for field in DECISION_FIELDS):
        raise ValueError('release run has only some decision fields')
    if hashlib.sha256(report_bytes).hexdigest() != run['eval_report_sha256']:
        raise ValueError('report differs from the selected report')
    if report['previous_diff']['previous']['report_sha256'] != run['previous_report_sha256']:
        raise ValueError('report previous differs from the frozen previous report')


Inputs = namedtuple('Inputs', 'row report evidence sidecars expected data')


def validate_inputs(country, rel, directory, report_path, signing=False):
    inputs = validated_inputs(country, rel, directory, report_path, signing)
    return inputs.row, inputs.report


def validated_inputs(country, rel, directory, report_path, signing=False, commit='refs/heads/main', verified_report_hash=None, signed_manifest=None):
    identity(country, rel)
    row_bytes = (directory / 'release.json').read_bytes()
    row = decode(row_bytes)
    report_bytes = report_path.read_bytes()
    report = decode(report_bytes)
    if not isinstance(row, dict) or row.get('country') != country or row.get('rel') != rel:
        raise ValueError('release row identity differs from inputs')
    validate_authorized(report, country, commit=commit, verified_report_hash=verified_report_hash, report_bytes=report_bytes)
    validate_report(report, country, rel, release_row=row)
    run = row.get('run')
    if not isinstance(run, dict) or run.get('complete') is not True or run.get('incomplete_items') != 0:
        raise ValueError('run must be complete with no incomplete items')
    refuse_unsupported_gap_policy(run)
    if not has_decision(run):
        if any(field in run for field in ('gap_policy', 'effective_unaccepted_gaps', 'stage_gaps_sha256')):
            raise ValueError('legacy run contains schema 3 gap fields')
        if type(run.get('unaccepted_gaps')) is not int or run['unaccepted_gaps'] != 0:
            raise ValueError('legacy run must have zero integer raw gaps')
    validate_selected_report(row, report, report_bytes, signing)
    positive(run.get('expected_items'), 'expected items')
    extensions(row.get('extensions'))
    positive(row.get('schema_version'), 'schema version')
    dump_hash = sha256(directory / 'corpus.dump')
    manifest_path = directory / 'MANIFEST.sha256'
    manifest_bytes = manifest_path.read_bytes()
    build_hash = hashlib.sha256(manifest_bytes).hexdigest()
    if report.get('dump_sha256') != dump_hash:
        raise ValueError('report dump hash differs from local dump')
    if report.get('build_artifact_sha256') != build_hash or run.get('build_artifact_sha256') != build_hash:
        raise ValueError('build manifest hash differs from report or release run')
    manifest_lines = manifest_bytes.decode().splitlines()
    dump_lines = [line for line in manifest_lines
                  if re.fullmatch(r'[0-9a-f]{64}  corpus\.dump', line)]
    if dump_lines != [dump_hash + '  corpus.dump']:
        raise ValueError('build manifest must name the dump hash exactly once')
    dump_size = (directory / 'corpus.dump').stat().st_size
    positive(dump_size, 'dump size')
    data = {'report.json': report_bytes, 'release.json': row_bytes}
    expected = {name: (hashlib.sha256(value).hexdigest(), len(value)) for name, value in data.items()}
    expected |= {'corpus.dump': (dump_hash, dump_size), 'MANIFEST.sha256': (build_hash, len(manifest_bytes))}
    if signed_manifest is not None and not signing:
        raise ValueError('signed schema is only valid for re-signing')
    schema, record, build_expected = verified_schema(directory, manifest_lines, row, signed_manifest, decode)
    if build_expected is not None:
        expected['build.json'] = build_expected
    contract = validate_gap_contract(record) if record is not None else None
    if contract is not None:
        report_expected = verified_knowledge_report(directory, manifest_lines, contract, country, rel, decode)
        if report_expected is not None:
            expected['knowledge-report.json'] = report_expected
        refuse_unsupported_gap_policy({'gap_policy': contract['gap_policy']})
    elif signing and (directory / 'knowledge-report.json').exists():
        raise ValueError('unsolicited knowledge report')
    evidence = None
    if schema >= 8:
        if record is None:
            raise ValueError('schema requires build record')
        evidence = dict(projection=record.get('heading_projection'),
                        scan_sha256=record.get('heading_scan_sha256'),
                        exclusions_sha256=record.get('heading_exclusions_sha256'))
        validate_heading_evidence(evidence)
    sidecars = None
    if has_decision(run):
        sidecars = validate_sidecars(row, report, report_bytes, directory, dump_hash, build_hash, record)
        expected |= {name: (sidecars['evidence'][RUN_FIELDS[name]], (directory / name).stat().st_size) for name in SIDECARS}
    elif row['schema_version'] == 9:
        raise ValueError('schema 9 requires evidence sidecars')
    return Inputs(row, report, evidence, sidecars, expected, data)


def validate_heading_evidence(value):
    if not isinstance(value, dict) or set(value) != {'projection', 'scan_sha256', 'exclusions_sha256'}:
        raise ValueError('invalid heading evidence fields')
    if type(value['projection']) is not int or value['projection'] != 1:
        raise ValueError('invalid heading evidence projection')
    for field in ('scan_sha256', 'exclusions_sha256'):
        require_match(r'[0-9a-f]{64}', value[field], 'heading evidence ' + field)


def release_name(value):
    require_match(r'[0-9]{8}(?:_[1-9][0-9]*)?', value, 'release name')
    date(int(value[:4]), int(value[4:6]), int(value[6:8]))


def validate_manifest(obj):
    keys = {'kind', 'version', 'repository', 'commit', 'country', 'rel', 'database',
            'sequence', 'previous', 'dump', 'report', 'build_artifact_sha256',
            'schema_version', 'extensions', 'recipes'}
    if not isinstance(obj, dict) or set(obj) - {'heading_review', 'heading_evidence', 'evidence', 'changes_projection'} != keys:
        raise ValueError('invalid corpus manifest fields')
    if 'heading_review' in obj:
        validate_heading_review(obj['heading_review'])
    if 'evidence' in obj:
        validate_evidence_field(obj['evidence'])
    require_listed(obj['repository'])
    for key, value in dict(kind='trachuan.corpus-release', version=1).items():
        if type(obj[key]) is not type(value) or obj[key] != value:
            raise ValueError(f'invalid {key}')
    if obj['country'] != 'vn':
        raise ValueError('invalid corpus country')
    release_name(obj['rel'])
    require_match(r'[0-9a-f]{40}', obj['commit'], 'commit')
    release_name(obj['previous'])
    positive(obj['sequence'], 'sequence')
    if type(obj['schema_version']) is not int or obj['schema_version'] not in SUPPORTED_SCHEMA_VERSIONS:
        raise ValueError('unsupported schema version')
    if obj['schema_version'] == 9:
        if 'evidence' not in obj:
            raise ValueError('missing corpus evidence')
        projection = obj.get('changes_projection')
        if (not isinstance(projection, dict) or set(projection) != {'version', 'sha256'} or
                type(projection['version']) is not int or projection['version'] != PROJECTION_VERSION):
            raise ValueError('invalid changes projection')
        require_match(r'[0-9a-f]{64}', projection['sha256'], 'changes projection hash')
    elif 'changes_projection' in obj:
        raise ValueError('changes projection is forbidden outside schema 9')
    if obj['schema_version'] >= 8:
        validate_heading_evidence(obj.get('heading_evidence'))
    elif 'heading_evidence' in obj:
        raise ValueError('heading evidence is forbidden below schema 8')
    if obj['database'] != f"corpus_{obj['country']}_{obj['rel']}":
        raise ValueError('database differs from release identity')
    dump, report = obj['dump'], obj['report']
    if not isinstance(dump, dict) or set(dump) != {'object', 'sha256', 'size'}:
        raise ValueError('invalid dump fields')
    if dump['object'] != f"{obj['country']}/{obj['rel']}/corpus.dump":
        raise ValueError('invalid dump object')
    require_match(r'[0-9a-f]{64}', dump['sha256'], 'dump hash')
    positive(dump['size'], 'dump size')
    if not isinstance(report, dict) or set(report) != {'sha256', 'quality_pass'} or report['quality_pass'] is not True:
        raise ValueError('invalid report fields')
    require_match(r'[0-9a-f]{64}', report['sha256'], 'report hash')
    require_match(r'[0-9a-f]{64}', obj['build_artifact_sha256'], 'build artifact hash')
    extensions(obj['extensions'])
    for version in obj['extensions'].values():
        require_match(r'[0-9]+(?:\.[0-9]+)+', version, 'extension version')
    recipes = obj['recipes']
    if not isinstance(recipes, dict) or set(recipes) != {'dense', 'chunk', 'lexical', 'retrieval'} or any(not isinstance(value, dict) or not value for value in recipes.values()):
        raise ValueError('invalid recipes')
    require_match(r'[0-9a-f]{64}', recipes['dense'].get('query_hash'), 'dense query hash')
    return obj


def read_manifest(data):
    obj = validate_manifest(decode(data, max_depth=900))
    if canonical(obj) != data:
        raise ValueError('corpus manifest is not canonical JSON')
    return obj


def manifest_fields(repository, commit, sequence, country, rel, directory, report_path, previous_report=None,
                    verified_report_hash=None, signed_manifest=None):
    row, report, evidence, sidecars, expected, _ = validated_inputs(
        country, rel, directory, report_path, signing=True, commit=None if verified_report_hash is not None else commit,
        verified_report_hash=verified_report_hash, signed_manifest=signed_manifest)
    if previous_report is not None:
        validate_report(report, country, rel, previous_report=previous_report, release_row=row)
    obj = dict(kind='trachuan.corpus-release', version=1, repository=repository,
               commit=commit, country=country, rel=rel, database=f'corpus_{country}_{rel}',
               sequence=sequence, previous=report['previous_diff']['previous']['rel'],
               dump=dict(object=f'{country}/{rel}/corpus.dump', sha256=report['dump_sha256'],
                         size=expected['corpus.dump'][1]),
               report=dict(sha256=expected['report.json'][0], quality_pass=True),
               build_artifact_sha256=report['build_artifact_sha256'],
               schema_version=row['schema_version'], extensions=row['extensions'],
               recipes={name: row[name + '_recipe'] for name in ('dense', 'chunk', 'lexical', 'retrieval')})
    if evidence is not None:
        obj['heading_evidence'] = evidence
    if sidecars is not None:
        obj['evidence'] = sidecars['evidence']
        if row['schema_version'] == 9:
            obj['changes_projection'] = sidecars['changes_projection']
    return obj


def create(repository, commit, sequence, country, rel, directory, report_path, previous_report=None,
           heading_reviews_path=None, verified_report_hash=None, signed_manifest=None):
    obj = manifest_fields(repository, commit, sequence, country, rel, directory, report_path, previous_report,
                          verified_report_hash=verified_report_hash, signed_manifest=signed_manifest)
    review = heading_review(rel, heading_reviews_path)
    if review is not None:
        obj['heading_review'] = review
    return canonical(validate_manifest(obj))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('command', choices=['validate', 'create'])
    parser.add_argument('country')
    parser.add_argument('rel')
    parser.add_argument('directory', type=Path)
    parser.add_argument('report', type=Path)
    parser.add_argument('--list-files', action='store_true')
    args = parser.parse_args()
    if args.command == 'validate':
        require_status_country(args.country)
        inputs = validated_inputs(args.country, args.rel, args.directory, args.report)
        if args.list_files:
            print('\n'.join(release_files(inputs.row, include_build='build.json' in inputs.expected,
                                          include_knowledge_report='knowledge-report.json' in inputs.expected)))
    else:
        if args.list_files:
            parser.error('--list-files requires validate')
        if os.environ['GITHUB_REF'] != 'refs/heads/main':
            raise ValueError('dispatch corpus release from main')
        from corpus_previous import check_remote
        from corpus_registry import existing_release
        repository = workflow()
        signed = existing_release(repository, args.country, args.rel, args.directory / 'authorization')
        verified_hash = signed['report']['sha256'] if signed is not None else None
        commit = os.environ['GITHUB_SHA']
        row, report, _, sidecars, _, _ = validated_inputs(
            args.country, args.rel, args.directory, args.report, signing=True,
            commit=None if verified_hash is not None else commit, verified_report_hash=verified_hash, signed_manifest=signed)
        if sidecars is not None:
            print('Open findings allowed: review {review}, info {info}'.format(**sidecars['open']))
            print('Findings against {rel}: new {new}, gone {gone}'.format(rel=sidecars['predecessor']['rel'], **sidecars['changed']))
        previous_report = check_remote(report, repository, release_row=row, sidecars=sidecars)
        (args.directory / 'manifest.json').write_bytes(create(
            repository, os.environ['GITHUB_SHA'], int(os.environ['GITHUB_RUN_NUMBER']),
            args.country, args.rel, args.directory, args.report, previous_report=previous_report,
            verified_report_hash=verified_hash, signed_manifest=signed))


if __name__ == '__main__':
    main()
