import hashlib
import json
import re

from corpus_gap_policy import DETECTORS, DETECTOR_HASHES, RECIPE_HASHES, check_gap_policy


def validate_gap_contract(record):
    variants = [key for key in record if isinstance(key, str) and key.lower() == 'gap_contract']
    if not variants:
        return None
    if variants != ['gap_contract']:
        raise ValueError('invalid gap contract spelling')
    value = record['gap_contract']
    fields = {'version', 'observation_contract', 'gap_policy', 'evidence_recipe_sha256',
              'detector_registry_sha256', 'detectors', 'knowledge_sha256', 'knowledge_report_sha256'}
    if not isinstance(value, dict) or set(value) != fields:
        raise ValueError('invalid gap contract fields')
    if type(value['version']) is not int or value['version'] != 1 or value['observation_contract'] != 'knowledge-stale-observation/1':
        raise ValueError('unsupported gap observation contract')
    mode = check_gap_policy(value['gap_policy'])['knowledge_stale']
    expected = json.loads(json.dumps(DETECTORS))
    next(item for item in expected if item['id'] == 'knowledge_stale')['severity'] = 'blocking' if mode == 'enforce' else 'review'
    if json.dumps(value['detectors'], sort_keys=True) != json.dumps(expected, sort_keys=True):
        raise ValueError('gap detector profile differs')
    if value['detector_registry_sha256'] != DETECTOR_HASHES[mode] or value['evidence_recipe_sha256'] != RECIPE_HASHES[mode]:
        raise ValueError('gap profile digest differs')
    for field in ('knowledge_sha256', 'knowledge_report_sha256'):
        if not isinstance(value[field], str) or not re.fullmatch(r'(?:none|[0-9a-f]{64})', value[field]):
            raise ValueError('invalid gap knowledge digest')
    if (value['knowledge_sha256'] == 'none') != (value['knowledge_report_sha256'] == 'none'):
        raise ValueError('incomplete gap knowledge digests')
    return value


SUPPORTED_SCHEMA_VERSIONS = frozenset((4, 5, 6, 7, 8, 9))


def verified_knowledge_report(directory, lines, contract, country, rel, decode):
    names = ('knowledge.yaml', 'knowledge-report.json')
    members = {}
    for name in names:
        matches = [line for line in lines if line.endswith('  ' + name)]
        expected = contract['knowledge_sha256' if name == names[0] else 'knowledge_report_sha256']
        if expected == 'none':
            if matches:
                raise ValueError('unexpected knowledge manifest member')
        elif matches != [expected + '  ' + name]:
            raise ValueError('invalid knowledge manifest member: ' + name)
        members[name] = expected
    path = directory / 'knowledge-report.json'
    if members['knowledge-report.json'] == 'none':
        if path.exists():
            raise ValueError('unsolicited knowledge report')
        return None
    with path.open('rb') as source:
        data = source.read(16 * 1024 * 1024 + 1)
    if not data or len(data) > 16 * 1024 * 1024:
        raise ValueError('invalid knowledge report size')
    digest = hashlib.sha256(data).hexdigest()
    if digest != members['knowledge-report.json']:
        raise ValueError('knowledge report differs from build manifest')
    report = decode(data.decode('utf-8'), max_depth=64)
    pending = [report]
    while pending:
        item = pending.pop()
        if isinstance(item, str):
            try:
                item.encode('utf-8')
            except UnicodeEncodeError as exc:
                raise ValueError('invalid knowledge report Unicode') from exc
        elif isinstance(item, dict):
            pending.extend(item.keys())
            pending.extend(item.values())
        elif isinstance(item, list):
            pending.extend(item)
        elif type(item) is int:
            if not -(2**63) <= item < 2**63:
                raise ValueError('knowledge report integer exceeds int64')
        elif item is not None and type(item) is not bool:
            raise ValueError('invalid knowledge report value')
    fields = {'schema', 'country', 'rel', 'knowledge_sha256', 'records', 'decisions'}
    if (not isinstance(report, dict) or set(report) != fields or type(report['schema']) is not int or
            report['schema'] != 2 or report['country'] != country or report['rel'] != rel or
            report['knowledge_sha256'] != members['knowledge.yaml'] or
            not isinstance(report['records'], list) or not isinstance(report['decisions'], list) or
            len(report['records']) + len(report['decisions']) > 20000):
        raise ValueError('invalid knowledge report envelope')
    previous = ''
    reasons = ('document_absent', 'baseline', 'incomplete', 'anchor_absent', 'ambiguous',
               'contract', 'number_norm', 'text_source', 'text', 'heading', 'ancestors')
    for record in report['records']:
        if (not isinstance(record, dict) or set(record) != {'id', 'kind', 'target_key', 'outcome', 'reason', 'observation'} or
                not all(isinstance(record[field], str) and record[field] for field in ('id', 'kind', 'target_key', 'outcome')) or
                record['id'] <= previous or record['kind'] not in ('provision_effect', 'relation') or
                record['outcome'] not in ('applied', 'redundant', 'stale')):
            raise ValueError('invalid knowledge report record')
        previous = record['id']
        observation = record['observation']
        if record['outcome'] == 'stale':
            if (record['reason'] not in reasons or not isinstance(observation, dict) or
                    set(observation) != {'entry', 'state'} or not isinstance(observation['entry'], list) or
                    not isinstance(observation['state'], list)):
                raise ValueError('invalid stale observation')
        elif record['reason'] is not None or observation is not None:
            raise ValueError('unexpected knowledge observation')
    previous = ''
    for decision in report['decisions']:
        if (not isinstance(decision, list) or len(decision) != 5 or
                not all(isinstance(decision[i], str) and decision[i] for i in (0, 1, 2, 4)) or
                decision[0] <= previous or type(decision[3]) is not int or decision[3] <= 0 or
                any(not re.fullmatch(r'sha256:[0-9a-f]{64}', decision[i]) for i in (1, 2))):
            raise ValueError('invalid knowledge decision')
        previous = decision[0]
    return digest, len(data)


def verified_schema(directory, lines, row, signed_manifest, decode):
    if signed_manifest is not None:
        if not isinstance(signed_manifest, dict):
            raise ValueError('invalid signed manifest')
        schema = signed_manifest.get('schema_version')
        if type(schema) is not int or schema not in SUPPORTED_SCHEMA_VERSIONS:
            raise ValueError('unsupported signed schema')
        if type(row.get('schema_version')) is not int or row['schema_version'] != schema:
            raise ValueError('release schema differs from signed schema')
        if schema < 8:
            return schema, None, None
    build_lines = [line for line in lines if line.endswith('  build.json')]
    if build_lines:
        if len(build_lines) != 1 or not re.fullmatch(r'[0-9a-f]{64}  build\.json', build_lines[0]):
            raise ValueError('invalid build.json manifest line')
        path = directory / 'build.json'
        if path.stat().st_size > 16 * 1024 * 1024:
            raise ValueError('build record exceeds size limit')
        with path.open('rb') as stream:
            data = stream.read(16 * 1024 * 1024 + 1)
        if len(data) > 16 * 1024 * 1024:
            raise ValueError('build record exceeds size limit')
        digest = hashlib.sha256(data).hexdigest()
        if build_lines[0] != digest + '  build.json':
            raise ValueError('build.json differs from build manifest')
        record = decode(data)
        if not isinstance(record, dict):
            raise ValueError('invalid build record')
        validate_gap_contract(record)
        if signed_manifest is None:
            schema = record.get('schema_version')
        expected = (digest, len(data))
    else:
        raise ValueError('build manifest requires build.json')
    if type(schema) is not int or schema not in SUPPORTED_SCHEMA_VERSIONS:
        raise ValueError('unsupported build schema')
    if type(row.get('schema_version')) is not int or row['schema_version'] != schema:
        raise ValueError('release schema differs from verified schema')
    if signed_manifest is not None and signed_manifest.get('schema_version') != schema:
        raise ValueError('signed schema differs from verified schema')
    return schema, record, expected
