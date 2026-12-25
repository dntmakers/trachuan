import hashlib
import json_parse
import os
import re
from datetime import date
from pathlib import Path
import subprocess
import tempfile

from corpus_evidence import require_predecessor
from corpus_manifest import decode_report, validate_report
from corpus_rules import has_decision
from corpus_recipe_shapes import retrieval_recipe
from recipe_numbers import same_json
from object_store import fetch_checked
from corpus_gap_policy import check_gap_policy, check_schema3_findings, findings_hash
from gap_profile import DETECTORS, DETECTOR_HASHES, RECIPE_HASHES
from corpus_gap_wire import MAX_INT, PROOF_JSON_LIMIT, predecessor_json, valid_anchor, valid_identity


HASH = re.compile(r'sha256:[0-9a-f]{64}\Z')
RELEASE = re.compile(r'([0-9]{8})(?:_([1-9][0-9]*))?\Z')
HISTORICAL_REGISTRIES = {
    '53c5f4b2ba02ce3ffa7c98ec15b4efa4ba9878047f8af85d9ed41bdfdd639534': False,
    '26b1fc88be8a44fd4c63d51ce161794681e3fa8534530c95def3c56e5569e3f9': True,
}


def decode_object(decoder, data, name, required=()):
    value = decoder(data)
    if not isinstance(value, dict):
        raise ValueError(name + ' must be a JSON object')
    for field in required:
        if field not in value:
            raise ValueError(f'{name} is missing {field}')
    return value


def release_key(value):
    if not isinstance(value, str) or (match := RELEASE.fullmatch(value)) is None:
        raise ValueError('invalid predecessor release name')
    day, suffix = match.groups()
    try:
        date(int(day[:4]), int(day[4:6]), int(day[6:]))
    except ValueError as exc:
        raise ValueError('invalid predecessor release date') from exc
    suffix = suffix or ''
    return day, len(suffix), suffix


def valid_document_key(value):
    return valid_identity(value) and value.startswith('vn:') and len(value) > 3 and not any(c in value for c in '#/?\\\\')


def bounded_ordinal(value, minimum):
    if not isinstance(value, str) or re.fullmatch(r'0|[1-9][0-9]*', value) is None:
        return False
    if value == '0':
        return minimum == 0
    maximum = str(MAX_INT)
    return (len(value), value) <= (len(maximum), maximum)


def finding_shape(finding, spec, rel, schema):
    keys = {'key', 'detector', 'subject', 'discriminator', 'fingerprint', 'semantics', 'severity', 'first_rel', 'status', 'carried'}
    if not isinstance(finding, dict) or set(finding) != keys:
        raise ValueError('invalid predecessor finding fields')
    if not all(isinstance(finding[field], str) and HASH.fullmatch(finding[field]) for field in ('key', 'fingerprint')):
        raise ValueError('invalid predecessor finding hash')
    subject = finding['subject']
    if (not isinstance(subject, dict) or set(subject) != {'type', 'fields'} or subject['type'] != spec['subject'] or
            not isinstance(subject['fields'], list) or any(not valid_identity(field) for field in subject['fields'])):
        raise ValueError('invalid predecessor finding subject')
    fields, detector = subject['fields'], finding['detector']
    lengths = {'report': 2, 'stage_item': 2, 'check_item': 4, 'document': 1, 'relation': 3, 'claim': 3}
    if len(fields) != lengths[subject['type']]:
        raise ValueError('invalid predecessor subject length')
    if subject['type'] == 'stage_item' and (fields[0] != 'build' or not valid_document_key(fields[1])):
        raise ValueError('invalid migrated stage subject')
    if subject['type'] in ('document', 'claim', 'check_item') and not valid_document_key(fields[0]):
        raise ValueError('invalid finding document key')
    if subject['type'] == 'relation':
        kinds = ('repeals', 'implements', 'legal_basis', 'cites', 'suspends', 'consolidates', 'guided_by',
                 'amends_supplements', 'replaces', 'references', 'unknown')
        if any(not valid_document_key(field) for field in fields[:2]) or fields[2] not in kinds:
            raise ValueError('invalid finding relation subject')
    if subject['type'] == 'report':
        origin, origin_id = fields
        pattern = r'[0-9a-f]{64}' if origin == 'issue_report' else r'[a-z0-9][a-z0-9._-]{0,63}'
        if origin not in ('issue_report', 'sc365', 'eval') or re.fullmatch(pattern, origin_id) is None:
            raise ValueError('invalid report subject')
    if subject['type'] == 'claim' and not valid_anchor(fields[1]):
        raise ValueError('invalid claim anchor')
    if subject['type'] == 'claim' and not bounded_ordinal(fields[2], 0):
        raise ValueError('invalid claim ordinal')
    if subject['type'] == 'check_item' and (fields[1] not in ('document_number', 'article_label') or
                                            not bounded_ordinal(fields[2], 1) or not bounded_ordinal(fields[3], 1)):
        raise ValueError('invalid check item subject')
    discriminator = finding['discriminator']
    if not isinstance(discriminator, str):
        raise ValueError('invalid predecessor discriminator')
    if detector == 'external_report':
        allowed = discriminator == 'none'
    elif detector == 'knowledge_stale':
        allowed = bool(discriminator) and '\x00' not in discriminator
    elif detector == 'raw_field_not_normalized':
        allowed = discriminator in ('number', 'title')
    else:
        allowed = discriminator == ''
    if not allowed or findings_hash([detector, subject['type'], fields, discriminator]) != finding['key']:
        raise ValueError('invalid predecessor finding key')
    semantics = 2 if detector == 'knowledge_stale' and schema == 3 else 1
    if type(finding['semantics']) is not int or finding['semantics'] != semantics or type(finding['carried']) is not bool:
        raise ValueError('invalid predecessor finding semantics or carry')
    if detector == 'knowledge_stale' and finding['carried']:
        raise ValueError('migrated predecessor cannot be carried')
    if finding['status'] not in ('open', 'accepted') or type(finding['status']) is not str:
        raise ValueError('invalid predecessor finding status')
    severity = finding['severity']
    allowed_severity = (spec['severity'],)
    if detector == 'unmatched_operative_claim' and (schema == 2 or not finding['carried']):
        allowed_severity = ('review', 'info')
    if not isinstance(severity, str) or severity not in allowed_severity:
        raise ValueError('invalid predecessor finding severity')
    if finding['status'] == 'open' and severity == 'blocking':
        raise ValueError('open blocking predecessor finding')
    if release_key(finding['first_rel']) > release_key(rel):
        raise ValueError('predecessor occurrence starts after release')


def validate_previous_findings(data, manifest, current_rel):
    obj = decode_object(predecessor_json, data, 'predecessor findings')
    if type(obj.get('schema')) is not int or obj['schema'] not in (2, 3):
        raise ValueError('invalid predecessor findings schema')
    schema = obj['schema']
    keys = {'schema', 'bindings', 'detectors', 'findings', 'new', 'gone', 'carried', 'unmatched'}
    if schema == 3:
        keys |= {'gap_policy', 'stage_gaps'}
    if set(obj) != keys:
        raise ValueError('invalid predecessor findings fields')
    bindings = obj['bindings']
    required = {'rel', 'dump_sha256', 'build_artifact_sha256', 'report_sha256', 'detector_registry_sha256',
                'predecessor_rel', 'predecessor_findings_sha256'}
    if schema == 3:
        required |= {'stage_gaps_sha256', 'evidence_recipe_sha256'}
    if not isinstance(bindings, dict) or set(bindings) != required:
        raise ValueError('invalid predecessor bindings')
    rel = manifest['rel']
    if release_key(rel) >= release_key(current_rel):
        raise ValueError('predecessor is not earlier than current release')
    for field, expected in (('rel', rel), ('dump_sha256', 'sha256:' + manifest['dump']['sha256']),
                            ('build_artifact_sha256', 'sha256:' + manifest['build_artifact_sha256']),
                            ('report_sha256', 'sha256:' + manifest['report']['sha256']),
                            ('predecessor_rel', manifest['previous'])):
        if bindings[field] != expected:
            raise ValueError('predecessor findings binding differs from signed manifest: ' + field)
    previous = bindings['predecessor_rel']
    if previous != 'none' and release_key(previous) >= release_key(rel):
        raise ValueError('invalid predecessor ancestry')
    previous_hash = bindings['predecessor_findings_sha256']
    if previous_hash != 'none' and (not isinstance(previous_hash, str) or HASH.fullmatch(previous_hash) is None):
        raise ValueError('invalid predecessor ancestry hash')
    registry = bindings['detector_registry_sha256']
    if not isinstance(registry, str) or HASH.fullmatch(registry) is None:
        raise ValueError('invalid predecessor registry')
    specs = [dict(spec) for spec in DETECTORS]
    if schema == 2:
        included = HISTORICAL_REGISTRIES.get(registry.removeprefix('sha256:'))
        if included is None:
            raise ValueError('unknown historical detector profile')
        specs = [spec for spec in specs if spec['id'] != 'knowledge_stale' and
                 (included or spec['id'] not in ('ocr_label_item_outside_labels', 'tree_transcription_divergence'))]
    else:
        modes = check_gap_policy(obj['gap_policy'])
        mode = modes['knowledge_stale']
        if registry != 'sha256:' + DETECTOR_HASHES[mode]:
            raise ValueError('unknown predecessor detector profile')
        for spec in specs:
            if spec['id'] == 'knowledge_stale':
                spec['severity'] = 'blocking' if mode == 'enforce' else 'review'
        for field in ('stage_gaps_sha256', 'evidence_recipe_sha256'):
            if not isinstance(bindings[field], str) or HASH.fullmatch(bindings[field]) is None:
                raise ValueError('invalid predecessor schema 3 binding')
        if bindings['evidence_recipe_sha256'] != 'sha256:' + RECIPE_HASHES[mode]:
            raise ValueError('unknown predecessor evidence recipe')
    by_id = {spec['id']: spec for spec in specs}
    counts = obj['detectors']
    if not isinstance(counts, dict) or set(counts) != set(by_id):
        raise ValueError('invalid predecessor detector set')
    for name, record in counts.items():
        if (not isinstance(record, dict) or set(record) != {'complete', 'severity', 'observed', 'not_observable', 'excluded'} or
                record['complete'] is not True or record['severity'] != by_id[name]['severity'] or
                any(type(record[field]) is not int or not 0 <= record[field] <= MAX_INT for field in ('observed', 'not_observable', 'excluded'))):
            raise ValueError('invalid predecessor detector counts')
    if not isinstance(obj['findings'], list):
        raise ValueError('invalid predecessor findings list')
    found = {}
    for finding in obj['findings']:
        if not isinstance(finding, dict) or not isinstance(finding.get('detector'), str) or finding['detector'] not in by_id:
            raise ValueError('unknown predecessor finding detector')
        finding_shape(finding, by_id[finding['detector']], rel, schema)
        if finding['carried'] or finding['first_rel'] != rel:
            if previous == 'none' or release_key(finding['first_rel']) > release_key(previous):
                raise ValueError('predecessor occurrence cannot be inherited')
        if finding['key'] in found:
            raise ValueError('duplicate predecessor finding key')
        found[finding['key']] = finding
    lists = {}
    for field in ('new', 'gone', 'carried'):
        values = obj[field]
        if (not isinstance(values, list) or any(not isinstance(value, str) or HASH.fullmatch(value) is None for value in values) or
                values != sorted(set(values))):
            raise ValueError('invalid predecessor ' + field + ' list')
        lists[field] = set(values)
    if lists['carried'] != {key for key, finding in found.items() if finding['carried']}:
        raise ValueError('predecessor carry list differs')
    if lists['new'] != {key for key, finding in found.items() if not finding['carried'] and finding['first_rel'] == rel}:
        raise ValueError('predecessor new list differs')
    if lists['gone'] & set(found) or lists['carried'] & (lists['new'] | lists['gone']):
        raise ValueError('invalid predecessor finding accounting')
    if not isinstance(obj['unmatched'], list):
        raise ValueError('invalid predecessor decisions')
    previous_id = ''
    decision_occurrences = set()
    for decision in obj['unmatched']:
        if (not isinstance(decision, dict) or set(decision) != {'id', 'key', 'fingerprint', 'semantics', 'first_rel'} or
                not isinstance(decision['id'], str) or re.fullmatch(r'[a-z0-9][a-z0-9-]{2,63}', decision['id']) is None or
                decision['id'] <= previous_id or
                any(not isinstance(decision[field], str) or HASH.fullmatch(decision[field]) is None for field in ('key', 'fingerprint')) or
                type(decision['semantics']) is not int or not 1 <= decision['semantics'] <= MAX_INT):
            raise ValueError('invalid predecessor decision')
        release_key(decision['first_rel'])
        occurrence = (decision['key'], decision['fingerprint'], decision['semantics'], decision['first_rel'])
        if occurrence in decision_occurrences:
            raise ValueError('duplicate predecessor unmatched occurrence')
        decision_occurrences.add(occurrence)
        previous_id = decision['id']
    if schema == 3:
        check_schema3_findings(obj, counts, modes)
    return obj


def load_previous_findings(manifest, current_rel, directory, client):
    if release_key(manifest['rel']) >= release_key(current_rel):
        raise ValueError('predecessor is not earlier than current release')
    evidence = manifest.get('evidence')
    if evidence is None:
        return None
    expected = evidence['findings_sha256']
    data = fetch_checked(client, 'trachuan-releases', f"{manifest['country']}/{manifest['rel']}/findings.json",
                         directory / 'previous-findings.json', PROOF_JSON_LIMIT, 'previous findings')
    if hashlib.sha256(data).hexdigest() != expected:
        raise ValueError('previous findings differ from signed manifest')
    return validate_previous_findings(data, manifest, current_rel)


def bind_previous_recipe(prior, manifest):
    recipe = manifest['recipes']['retrieval']
    if not retrieval_recipe(recipe):
        raise ValueError('previous signed retrieval recipe missing or invalid')
    if prior.get('version') in (2, 3, 4, 5) and not isinstance(prior.get('retrieval_recipe'), dict):
        raise ValueError(f"previous version {prior['version']} retrieval recipe missing")
    if 'retrieval_recipe' in prior and (not retrieval_recipe(prior['retrieval_recipe']) or
                                        not same_json(prior['retrieval_recipe'], recipe)):
        raise ValueError('previous report retrieval recipe differs from signed manifest')
    return prior | {'retrieval_recipe': recipe}


def verified_previous(report, directory, client, repository, release_row=None, sidecars=None, verifier=None):
    from corpus_registry import release

    previous = report['previous_diff']['previous']
    country, rel = previous['country'], previous['rel']
    manifest = release(repository, country, rel, directory / 'previous-manifest', verifier=verifier)
    if manifest['country'] != country or manifest['rel'] != rel:
        raise ValueError('previous manifest identity differs from report')
    run = release_row.get('run') if isinstance(release_row, dict) else None
    opted_in = isinstance(run, dict) and 'gap_policy' in run
    if opted_in and not has_decision(run):
        raise ValueError('gap proof requires a previous report decision')
    if isinstance(run, dict) and has_decision(run):
        if sidecars is None:
            raise ValueError('a release with a decision needs its evidence checked against the previous manifest')
        require_predecessor(sidecars, manifest)
        if opted_in and sidecars['predecessor'].get('rel') != rel:
            raise ValueError('gap proof predecessor identity differs from signed manifest')
    data = fetch_checked(client, 'trachuan-releases', f'{country}/{rel}/report.json',
                         directory / 'previous-report.json', PROOF_JSON_LIMIT, 'previous report')
    digest = hashlib.sha256(data).hexdigest()
    if digest != previous['report_sha256'] or digest != manifest['report']['sha256']:
        raise ValueError('previous report SHA-256 differs from report or signed manifest')
    prior = bind_previous_recipe(decode_object(decode_report, data, 'previous report'), manifest)
    validate_report(report, report['country'], report['rel'], previous_report=prior, release_row=release_row)
    if opted_in:
        sidecars['previous_findings'] = load_previous_findings(manifest, report['rel'], directory, client)
    return prior


def remote_previous(report, directory, repository, release_row=None, sidecars=None, verifier=None):
    endpoint = os.environ['OCI_S3_ENDPOINT']
    if not endpoint.startswith('https://') or '@' in endpoint:
        raise ValueError('OCI_S3_ENDPOINT must be HTTPS without credentials')
    env = dict(os.environ, AWS_REQUEST_CHECKSUM_CALCULATION='when_required',
               AWS_DEFAULT_REGION='ap-singapore-1', AWS_REGION='ap-singapore-1')
    command = ['aws']
    config = directory / 's3-config'
    config.write_text('[default]\nregion = ap-singapore-1\ns3 =\n'
                      '    addressing_style = path\n    signature_version = s3v4\n')
    env['AWS_CONFIG_FILE'] = str(config)
    command += ['--endpoint-url', endpoint, '--no-cli-pager', 's3api']

    def client(args):
        result = subprocess.run([*command, '--output', 'json', *args], check=True,
                                capture_output=True, text=True, env=env)
        return json_parse.loads(result.stdout)

    return verified_previous(report, directory, client, repository, release_row=release_row, sidecars=sidecars, verifier=verifier)


def check_remote(report, repository, release_row=None, sidecars=None, verifier=None):
    with tempfile.TemporaryDirectory() as temporary:
        return remote_previous(report, Path(temporary), repository, release_row=release_row, sidecars=sidecars, verifier=verifier)
