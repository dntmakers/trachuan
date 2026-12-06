import hashlib
import json

from manifest import require_match
from corpus_projection import KINDS, VERSION, project
from corpus_gap_policy import (check_gap_policy, check_schema3_findings, refuse_unsupported_gap_policy,
                               validate_gap_counters)

FINDINGS, IDENTITY, CHANGES = 'findings.json', 'identity.jsonl', 'changes.jsonl'
SIDECARS = (FINDINGS, IDENTITY, CHANGES)
RUN_FIELDS = {FINDINGS: 'findings_sha256', IDENTITY: 'identity_sha256', CHANGES: 'changes_sha256'}
LIMITS = {FINDINGS: 16 * 1024**2, IDENTITY: 1024**3, CHANGES: 1024**3}
LINE_LIMIT = 1024**2
FINDINGS_SCHEMA = 2
FINDINGS_SCHEMA_3 = 3
SUMMARY_SCHEMA = 1
SEVERITIES = ('blocking', 'review', 'info')
IDENTITY_TYPES = ('document', 'provision', 'relation')
CHANGE_TYPES = ('document', 'document_key', 'document_legal', 'document_metadata', 'document_provenance',
                'provision', 'provision_classification', 'provision_validity', 'relation')
IDENTITY_RELATION_FIELDS = {'type', 'kind', 'method', 'source', 'target', 'count'}
CHANGE_RELATION_FIELDS = IDENTITY_RELATION_FIELDS | {'change'}
RELATION_END_FIELDS = {'key', 'number', 'in_release', 'anchor', 'exact', 'named', 'node'}
RELATION_END_REQUIRED = {'key', 'number', 'in_release', 'anchor'}
RELATION_INT64_MAX = 2**63 - 1
FINDINGS_KEYS = {'schema', 'bindings', 'detectors', 'findings', 'new', 'gone', 'carried', 'unmatched'}
DETECTOR_KEYS = {'complete', 'severity', 'observed', 'not_observable', 'excluded'}


def prefixed(digest):
    return 'sha256:' + digest


def bare_or_none(value, name):
    if value == 'none':
        return value
    require_match(r'sha256:[0-9a-f]{64}', value, name)
    return value.removeprefix('sha256:')


def decoded(data):
    from corpus_manifest import decode
    return decode(data)


def check_detectors(detectors):
    if not isinstance(detectors, dict):
        raise ValueError('invalid findings detectors')
    for name, entry in detectors.items():
        if not isinstance(entry, dict) or set(entry) != DETECTOR_KEYS:
            raise ValueError('invalid detector entry: ' + name)
        if entry['complete'] is not True:
            raise ValueError('detector not complete: ' + name)
        if entry['severity'] not in SEVERITIES:
            raise ValueError('invalid detector severity: ' + name)
        if any(type(entry[field]) is not int or entry[field] < 0 for field in ('observed', 'not_observable', 'excluded')):
            raise ValueError('invalid detector counts: ' + name)


def check_findings(findings, base, previous_rel):
    if not isinstance(findings, dict):
        raise ValueError('invalid findings fields')
    schema = findings.get('schema')
    expected = FINDINGS_KEYS if schema == FINDINGS_SCHEMA else FINDINGS_KEYS | {'gap_policy', 'stage_gaps'}
    if type(schema) is not int or schema not in (FINDINGS_SCHEMA, FINDINGS_SCHEMA_3) or set(findings) != expected:
        raise ValueError('invalid findings fields or schema')
    bindings = findings['bindings']
    binding_fields = set(base) | {'detector_registry_sha256', 'predecessor_rel', 'predecessor_findings_sha256'}
    if schema == FINDINGS_SCHEMA_3:
        binding_fields |= {'stage_gaps_sha256', 'evidence_recipe_sha256'}
    if not isinstance(bindings, dict) or set(bindings) != binding_fields:
        raise ValueError('invalid findings bindings')
    if schema == FINDINGS_SCHEMA_3:
        for field in ('stage_gaps_sha256', 'evidence_recipe_sha256'):
            require_match(r'sha256:[0-9a-f]{64}', bindings[field], field)
    for key, value in base.items():
        if bindings[key] != value:
            raise ValueError('findings binding differs from the release: ' + key)
    require_match(r'sha256:[0-9a-f]{64}', bindings['detector_registry_sha256'], 'detector registry hash')
    if bindings['predecessor_rel'] != previous_rel:
        raise ValueError("findings predecessor differs from the report's previous_diff")
    predecessor = bare_or_none(bindings['predecessor_findings_sha256'], 'predecessor findings hash')
    detectors = findings['detectors']
    check_detectors(detectors)
    if any(not isinstance(findings[key], list) for key in ('findings', 'new', 'gone', 'carried', 'unmatched')):
        raise ValueError('invalid findings lists')
    gap_contract = None
    if schema == FINDINGS_SCHEMA_3:
        modes = check_gap_policy(findings['gap_policy'])
        gap_contract = check_schema3_findings(findings, detectors, modes)
    counts = dict(review=0, info=0)
    for finding in findings['findings']:
        if not isinstance(finding, dict) or not isinstance(finding.get('detector'), str) or finding.get('status') not in ('open', 'accepted'):
            raise ValueError('invalid finding')
        if finding['status'] != 'open':
            continue
        entry = detectors.get(finding['detector'])
        if entry is None or entry['severity'] == 'blocking':
            raise ValueError('open finding of a blocking or unlisted detector: ' + str(finding.get('key')))
        counts[entry['severity']] += 1
    return predecessor, counts, dict(new=len(findings['new']), gone=len(findings['gone'])), gap_contract


def compact(record):
    text = json.dumps(record, ensure_ascii=False, separators=(',', ':'))
    return text.replace('\u2028', '\\u2028').replace('\u2029', '\\u2029').encode()


def relation_end(value):
    if not isinstance(value, dict) or set(value) - RELATION_END_FIELDS or not RELATION_END_REQUIRED <= set(value):
        raise ValueError('invalid relation end fields')
    if (value['key'] is not None and not isinstance(value['key'], str) or
            not isinstance(value['number'], str) or type(value['in_release']) is not bool or
            value['anchor'] is not None and not isinstance(value['anchor'], str) or
            'exact' in value and type(value['exact']) is not bool or
            any(name in value and not isinstance(value[name], str) for name in ('named', 'node'))):
        raise ValueError('invalid relation end')


def relation_key(record, body, relation_change_required):
    has_change = 'change' in record
    tail = ['change', 'count'] if relation_change_required else ['count']
    fields = CHANGE_RELATION_FIELDS if relation_change_required else IDENTITY_RELATION_FIELDS
    if set(record) != fields or has_change != relation_change_required:
        raise ValueError('invalid relation record fields')
    relation_end(record['source'])
    relation_end(record['target'])
    if (list(record)[-len(tail):] != tail or type(record['count']) is not int or
            record['count'] < 1 or record['count'] > RELATION_INT64_MAX):
        raise ValueError('relation record must end with its change and a positive int64 count')
    if (not isinstance(record['kind'], str) or not isinstance(record['method'], str) or
            relation_change_required and record['change'] not in ('added', 'removed')):
        raise ValueError('invalid relation record')
    key = compact({name: value for name, value in record.items() if name not in tail})[:-1]
    if not body.startswith(key):
        raise ValueError('invalid relation record')
    return key


def order_key(record, body, relation_change_required):
    kind = record['type']
    if kind == 'relation':
        return relation_key(record, body, relation_change_required)
    fields = ('key', 'anchor') if kind.startswith('provision') else ('key',)
    if any(not isinstance(record.get(name), str) for name in fields):
        raise ValueError('invalid ' + kind + ' record')
    return tuple(record[name] for name in fields)


def scan_lines(path, types, check_header, relation_change_required):
    digest, header, records, last = hashlib.sha256(), None, 0, ('', None)
    with path.open('rb') as stream:
        while line := stream.readline(LINE_LIMIT + 2):
            digest.update(line)
            if len(line.rstrip(b'\n')) > LINE_LIMIT:
                raise ValueError(path.name + ' line exceeds 1 MiB')
            if not line.endswith(b'\n'):
                raise ValueError(path.name + ' does not end its last line')
            body = line[:-1]
            record = decoded(body)
            if compact(record) != body:
                raise ValueError(path.name + ' line is not compact JSON')
            if header is None:
                header = check_header(record)
                continue
            if not isinstance(record, dict) or record.get('type') not in types:
                raise ValueError(path.name + ' holds an unknown record type')
            key = (record['type'], order_key(record, body, relation_change_required))
            if key[0] < last[0] or (key[0] == last[0] and key[1] <= last[1]):
                raise ValueError(path.name + ' records are out of order')
            last, records = key, records + 1
    if header is None:
        raise ValueError(path.name + ' has no header')
    return digest.hexdigest(), header, records


def summary_header(record, keys):
    if not isinstance(record, dict) or set(record) != keys:
        raise ValueError('invalid summary header')
    if type(record['schema']) is not int or record['schema'] != SUMMARY_SCHEMA:
        raise ValueError('unsupported summary schema')
    return record


def identity_header(base):
    def check(record):
        summary_header(record, {'schema', 'bindings'})
        if record['bindings'] != base:
            raise ValueError('identity bindings differ from the release')
        return record
    return check


def changes_header(base, previous_rel):
    def check(record):
        summary_header(record, {'schema', 'bindings', 'baseline'})
        bindings = record['bindings']
        if not isinstance(bindings, dict) or set(bindings) != set(base) | {'predecessor_rel', 'predecessor_identity_sha256'}:
            raise ValueError('invalid changes bindings')
        if any(bindings[key] != value for key, value in base.items()):
            raise ValueError('changes bindings differ from the release')
        if bindings['predecessor_rel'] != previous_rel:
            raise ValueError("changes predecessor differs from the report's previous_diff")
        predecessor = bare_or_none(bindings['predecessor_identity_sha256'], 'predecessor identity hash')
        if record['baseline'] is not (predecessor == 'none'):
            raise ValueError('changes baseline disagrees with its predecessor')
        return predecessor
    return check


class ProjectionReader:
    def __init__(self, source):
        self.source = source
        self.digests = []
        self.digest = None

    def tell(self):
        return self.source.tell()

    def seek(self, offset, whence=0):
        if self.digest is not None:
            self.digests.append(self.digest.hexdigest())
        self.digest = hashlib.sha256()
        return self.source.seek(offset, whence)

    def readline(self, size):
        data = self.source.readline(size)
        self.digest.update(data)
        return data

    def sums(self):
        return self.digests + [self.digest.hexdigest()]


def validate_projection(row, record, path, changes_hash):
    if not isinstance(record, dict):
        raise ValueError('missing projection build record')
    stored = record.get('changes_projection')
    counts = record.get('changes_counts')
    if not isinstance(stored, dict) or set(stored) != {'version', 'sha256'}:
        raise ValueError('invalid changes projection')
    if type(stored['version']) is not int or stored['version'] != VERSION:
        raise ValueError('unsupported changes projection version')
    require_match(r'[0-9a-f]{64}', stored['sha256'], 'changes projection hash')
    if (not isinstance(counts, dict) or set(counts) != set(KINDS) or
            any(type(value) is not int or value < 0 for value in counts.values())):
        raise ValueError('invalid changes projection counts')
    with path.open('rb') as stream:
        reader = ProjectionReader(stream)
        result = project(reader, row['country'])
        if reader.sums() != [changes_hash, changes_hash]:
            raise ValueError('changes differ from verified sidecar')
    if result.digest != stored['sha256'] or result.counts != counts:
        raise ValueError('changes projection differs from build')
    return {'version': VERSION, 'sha256': result.digest}


def validate_sidecars(row, report, report_bytes, directory, dump_hash, build_hash, build_record=None):
    run = row['run']
    for name in SIDECARS:
        require_match(r'[0-9a-f]{64}', run.get(RUN_FIELDS[name]), 'release run ' + RUN_FIELDS[name])
        path = directory / name
        if not path.is_file():
            raise ValueError('evidence file missing: ' + name)
        if path.stat().st_size > LIMITS[name]:
            raise ValueError(name + ' exceeds its size limit')
    previous_rel = report['previous_diff']['previous']['rel']
    base = dict(rel=row['rel'], dump_sha256=prefixed(dump_hash), build_artifact_sha256=prefixed(build_hash),
                report_sha256=prefixed(hashlib.sha256(report_bytes).hexdigest()))
    data = (directory / FINDINGS).read_bytes()
    digests = {FINDINGS: hashlib.sha256(data).hexdigest()}
    decoded_findings = decoded(data)
    refuse_unsupported_gap_policy(run, decoded_findings)
    predecessor_findings, counts, changed, gap_contract = check_findings(decoded_findings, base, previous_rel)
    validate_gap_counters(run, gap_contract)
    digests[IDENTITY], _, _ = scan_lines(directory / IDENTITY, IDENTITY_TYPES, identity_header(base), False)
    digests[CHANGES], predecessor_identity, records = scan_lines(
        directory / CHANGES, CHANGE_TYPES, changes_header(base, previous_rel), True)
    if predecessor_identity == 'none' and records:
        raise ValueError('baseline changes list records')
    for name, digest in digests.items():
        if run[RUN_FIELDS[name]] != digest:
            raise ValueError(name + ' differs from release.json')
    result = dict(evidence={RUN_FIELDS[name]: digests[name] for name in SIDECARS},
                  predecessor=dict(rel=previous_rel, findings_sha256=predecessor_findings, identity_sha256=predecessor_identity),
                  open=counts, changed=changed)
    if row.get('schema_version') == 9:
        result['changes_projection'] = validate_projection(row, build_record, directory / CHANGES, digests[CHANGES])
    return result


def require_predecessor(sidecars, manifest):
    evidence = manifest.get('evidence')
    expected = ('none', 'none') if evidence is None else (evidence['findings_sha256'], evidence['identity_sha256'])
    predecessor = sidecars['predecessor']
    if (predecessor['findings_sha256'], predecessor['identity_sha256']) != expected:
        raise ValueError('evidence predecessor differs from the previous signed manifest')


def validate_evidence_field(value):
    if not isinstance(value, dict) or set(value) != set(RUN_FIELDS.values()):
        raise ValueError('invalid evidence fields')
    for field, digest in value.items():
        require_match(r'[0-9a-f]{64}', digest, 'evidence ' + field)
