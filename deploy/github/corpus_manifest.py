import argparse
from collections import namedtuple
from contextlib import ExitStack
import hashlib
import os
from pathlib import Path
import re

from manifest import canonical, positive, require_match
from repositories import workflow
from signing import unique_object
from artifact_snapshot import SnapshotDirectory, SnapshotFile
from upload_source import HeldFile
from corpus_build_schema import validate_gap_contract, verified_knowledge_report, verified_schema
from corpus_cohorts import cohort_counts
from corpus_heading_review import heading_review
from corpus_comparison import check_mrr_fields, finite_report_values, validate_comparisons, versions
from corpus_evidence import LIMITS as EVIDENCE_LIMITS, RUN_FIELDS, SIDECARS, validate_sidecars
from corpus_gap_policy import refuse_unsupported_gap_policy
from corpus_fixture_history import FixtureHistory
from corpus_floors import check_floors
from corpus_manifest_schema import (decode, decode_report, extensions, identity, read_manifest, validate_heading_evidence,
                                    validate_manifest)
from corpus_old_product import check_rejection_records
from corpus_period import check_partition, check_period, check_record_fields, no_historical_policy
from corpus_recipes import validate_recipes
from corpus_report_contract import check_comparisons, no_research_override, non_regression_contract
from corpus_revision import validate_version_three
from corpus_rules import DECISION_FIELDS, has_decision, older_shape_allowed, require_status_country
from corpus_warning import validate_authorized


def sha256(path):
    if isinstance(path, HeldFile):
        return path.preflight[0]
    if isinstance(path, SnapshotFile):
        path.stat()
        return path.digest
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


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
    finite_report_values(report)
    if report.get('country') != country or report.get('rel') != rel:
        raise ValueError('report identity differs from inputs')
    if report.get('status') != 'complete' or report.get('quality_pass') is not True or report.get('release_eligible') is not False:
        raise ValueError('report must have completed quality checks and release_eligible false')
    if report['version'] >= 3:
        no_historical_policy(report)
    if release_row is not None:
        validate_recipes(release_row, report)
    scanned = report
    if report['version'] >= 2 and release_row is not None:
        scanned = {key: value for key, value in report.items() if key != 'retrieval_recipe'}
    no_research_override(scanned)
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


def validate_selected_report(row, report, report_bytes):
    run = row['run']
    if not has_decision(run):
        if not older_shape_allowed(row['country'], row['rel']):
            raise ValueError('release run has no selected report decision')
        return
    if not all(field in run for field in DECISION_FIELDS):
        raise ValueError('release run has only some decision fields')
    if hashlib.sha256(report_bytes).hexdigest() != run['eval_report_sha256']:
        raise ValueError('report differs from the selected report')
    if report['previous_diff']['previous']['report_sha256'] != run['previous_report_sha256']:
        raise ValueError('report previous differs from the frozen previous report')


Inputs = namedtuple('Inputs', 'row report evidence sidecars expected data')
LAW_LIMITS = {'release.json': 16 * 1024**2, 'report.json': 16 * 1024**2, 'corpus.dump': 16 * 1024**3,
              'MANIFEST.sha256': 1024**2, 'build.json': 16 * 1024**2, 'knowledge-report.json': 16 * 1024**2,
              **EVIDENCE_LIMITS}


def captured_report(stack, snapshot, directory, report_path):
    if os.path.abspath(report_path) == os.path.abspath(Path(directory) / 'report.json'):
        return snapshot / 'report.json'
    report = SnapshotFile(report_path, LAW_LIMITS['report.json'], snapshot.directory)
    stack.callback(report.close)
    return report


def validate_inputs(country, rel, directory, report_path, signing=False):
    inputs = validated_inputs(country, rel, directory, report_path, signing)
    return inputs.row, inputs.report


def validated_inputs(country, rel, directory, report_path, signing=False, commit='refs/heads/main'):
    identity(country, rel)
    row_bytes = (directory / 'release.json').read_bytes()
    row = decode(row_bytes)
    report_bytes = report_path.read_bytes()
    report = decode_report(report_bytes)
    if not isinstance(row, dict) or row.get('country') != country or row.get('rel') != rel:
        raise ValueError('release row identity differs from inputs')
    validate_authorized(report, country, commit=commit)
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
    validate_selected_report(row, report, report_bytes)
    positive(run.get('expected_items'), 'expected items')
    extensions(row.get('extensions'))
    positive(row.get('schema_version'), 'schema version')
    dump = directory / 'corpus.dump'
    dump_hash = sha256(dump)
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
    dump_size = dump.stat().st_size
    positive(dump_size, 'dump size')
    data = {'report.json': report_bytes, 'release.json': row_bytes}
    expected = {name: (hashlib.sha256(value).hexdigest(), len(value)) for name, value in data.items()}
    expected |= {'corpus.dump': (dump_hash, dump_size), 'MANIFEST.sha256': (build_hash, len(manifest_bytes))}
    schema, record, build_expected = verified_schema(directory, manifest_lines, row, decode)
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


def manifest_fields(repository, commit, sequence, country, rel, directory, report_path, previous_report=None):
    inputs = validated_inputs(country, rel, directory, report_path, signing=True, commit=commit)
    return manifest_fields_from_inputs(repository, commit, sequence, country, rel, inputs, previous_report)


def manifest_fields_from_inputs(repository, commit, sequence, country, rel, inputs, previous_report=None):
    row, report, evidence, sidecars, expected, _ = inputs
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


def require_first_signing(existing, country, rel):
    if existing is not None:
        raise ValueError(f'{country}-{rel} is already signed: sign it again with an empty release SHA-256')


def create(repository, commit, sequence, country, rel, directory, report_path, previous_report=None,
           heading_reviews_path=None):
    with ExitStack() as stack:
        snapshot = stack.enter_context(SnapshotDirectory(directory, LAW_LIMITS, digest_only=('corpus.dump',)))
        report = captured_report(stack, snapshot, directory, report_path)
        inputs = validated_inputs(country, rel, snapshot, report, signing=True, commit=commit)
        return create_from_inputs(repository, commit, sequence, country, rel, inputs, previous_report, heading_reviews_path)


def create_from_inputs(repository, commit, sequence, country, rel, inputs, previous_report=None, heading_reviews_path=None):
    obj = manifest_fields_from_inputs(repository, commit, sequence, country, rel, inputs, previous_report)
    from recipe_spelling import law as require_recipe_spelling
    require_recipe_spelling(inputs.data['release.json'], inputs.data['report.json'])
    review = heading_review(rel, heading_reviews_path)
    if review is not None:
        obj['heading_review'] = review
    return canonical(validate_manifest(obj))


def signing_inputs(repository, commit, sequence, country, rel, snapshot, report_path, report_sha256, release_sha256):
    from corpus_dump import require_verified_projection
    from corpus_previous import check_remote
    from corpus_sealed import MANIFEST_LIMIT
    from corpus_verified import require_verified
    from recipe_spelling import law as require_recipe_spelling
    require_match(r'[0-9a-f]{64}', report_sha256, 'report SHA-256')
    require_match(r'[0-9a-f]{64}', release_sha256, 'release SHA-256')
    inputs = validated_inputs(country, rel, snapshot, report_path, signing=True, commit=commit)
    if hashlib.sha256(inputs.data['report.json']).hexdigest() != report_sha256:
        raise ValueError('report differs from the dispatched SHA-256')
    if hashlib.sha256(inputs.data['release.json']).hexdigest() != release_sha256:
        raise ValueError('release.json differs from the dispatched SHA-256')
    previous_report = check_remote(inputs.report, repository, release_row=inputs.row, sidecars=inputs.sidecars)
    data = create_from_inputs(repository, commit, sequence, country, rel, inputs, previous_report=previous_report)
    if len(data) > MANIFEST_LIMIT:
        raise ValueError('law manifest exceeds size limit')
    require_recipe_spelling(inputs.data['release.json'], inputs.data['report.json'], data)
    manifest = read_manifest(data)
    require_verified(manifest)
    require_verified_projection(manifest)
    return inputs, data, manifest


def prepare_first(args, repository, commit):
    with ExitStack() as stack:
        snapshot = stack.enter_context(SnapshotDirectory(args.directory, LAW_LIMITS, digest_only=('corpus.dump',)))
        report_path = captured_report(stack, snapshot, args.directory, args.report)
        inputs, data, _ = signing_inputs(repository, commit, int(os.environ['GITHUB_RUN_NUMBER']), args.country, args.rel,
                                         snapshot, report_path, os.environ['REPORT_SHA256'], os.environ['RELEASE_SHA256'])
        if inputs.sidecars is not None:
            print('Open findings allowed: review {review}, info {info}'.format(**inputs.sidecars['open']))
            print('Findings against {rel}: new {new}, gone {gone}'.format(rel=inputs.sidecars['predecessor']['rel'], **inputs.sidecars['changed']))
        (args.directory / 'manifest.json').write_bytes(data)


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
        from corpus_registry import existing_release
        repository = workflow()
        require_first_signing(existing_release(repository, args.country, args.rel, args.directory / 'authorization'),
                              args.country, args.rel)
        prepare_first(args, repository, os.environ['GITHUB_SHA'])


if __name__ == '__main__':
    main()
