import json
from dataclasses import dataclass

from corpus_gap_observation import HASH, ID, document_key, knowledge_stale_hashes, validated_observation
from corpus_gap_policy import GAP_KINDS, check_gap_policy, findings_hash
from corpus_gap_wire import predecessor_json


@dataclass(frozen=True)
class VerifiedPredecessorFindings:
    findings: list


def verify_knowledge_stale_coverage(records_data, findings, previous):
    records = predecessor_json(records_data)
    if not isinstance(records, list) or len(records) > 20000:
        raise ValueError('invalid knowledge report records')
    if not isinstance(previous, VerifiedPredecessorFindings) or not isinstance(previous.findings, list):
        raise ValueError('verified predecessor findings required')
    if not isinstance(findings, dict) or type(findings.get('schema')) is not int or findings['schema'] != 3:
        raise ValueError('schema 3 findings required')
    mode = check_gap_policy(findings.get('gap_policy'))['knowledge_stale']
    severity = 'blocking' if mode == 'enforce' else 'review'
    rows = findings.get('stage_gaps')
    current = findings.get('findings')
    if not isinstance(rows, list) or not isinstance(current, list):
        raise ValueError('invalid gap or finding list')
    gaps = {}
    previous_row = None
    for row in rows:
        if not isinstance(row, dict) or set(row) != {'stage', 'item_key', 'kind', 'detail', 'finding_key'}:
            raise ValueError('invalid stage gap fields')
        fields = [row[key] for key in ('stage', 'item_key', 'kind', 'detail')]
        if (any(not isinstance(field, str) or '\x00' in field for field in fields) or
                fields[0] not in ('discover', 'expand', 'fetch', 'extract', 'relate', 'chunk', 'embed', 'build', 'eval') or
                not fields[1] or fields[2] not in GAP_KINDS):
            raise ValueError('invalid stage gap identity')
        order = tuple(fields)
        if previous_row is not None and order <= previous_row:
            raise ValueError('stage gaps are not uniquely sorted')
        previous_row = order
        key = row['finding_key']
        if fields[2] != 'knowledge_stale':
            if key is not None:
                raise ValueError('unmigrated gap has finding key')
            continue
        if fields[0] != 'build' or not isinstance(key, str) or HASH.fullmatch(key) is None or key in gaps:
            raise ValueError('invalid migrated gap')
        gaps[key] = fields
    migrated = {}
    all_keys = set()
    for finding in current:
        if (not isinstance(finding, dict) or not isinstance(finding.get('key'), str) or
                HASH.fullmatch(finding['key']) is None or finding['key'] in all_keys):
            raise ValueError('invalid or duplicate finding key')
        all_keys.add(finding['key'])
        if finding.get('detector') == 'knowledge_stale':
            migrated[finding['key']] = finding
    gone = findings.get('gone')
    carried = findings.get('carried')
    for keys in (gone, carried):
        if (not isinstance(keys, list) or any(not isinstance(key, str) or HASH.fullmatch(key) is None for key in keys) or
                keys != sorted(set(keys))):
            raise ValueError('invalid finding accounting list')
    gone, carried = set(gone), set(carried)
    if gone & carried:
        raise ValueError('gone finding cannot be carried')
    observed = set()
    prior_keys = set()
    prior_migrated = set()
    for finding in previous.findings:
        if (not isinstance(finding, dict) or not isinstance(finding.get('key'), str) or
                HASH.fullmatch(finding['key']) is None or finding['key'] in prior_keys):
            raise ValueError('invalid or duplicate predecessor finding')
        prior_keys.add(finding['key'])
        if finding.get('detector') != 'knowledge_stale':
            continue
        subject = finding.get('subject')
        if (not isinstance(subject, dict) or set(subject) != {'type', 'fields'} or subject['type'] != 'stage_item' or
                not isinstance(subject['fields'], list) or len(subject['fields']) != 2 or subject['fields'][0] != 'build' or
                not document_key(subject['fields'][1]) or type(finding.get('semantics')) is not int or finding['semantics'] != 2 or
                finding.get('carried') is not False or not isinstance(finding.get('discriminator'), str) or
                not finding['discriminator'] or '\x00' in finding['discriminator'] or
                not isinstance(finding.get('fingerprint'), str) or HASH.fullmatch(finding['fingerprint']) is None or
                finding['key'] != findings_hash(['knowledge_stale', 'stage_item', subject['fields'], finding['discriminator']])):
            raise ValueError('invalid migrated predecessor finding')
        prior_migrated.add(finding['key'])
        observed.add(subject['fields'][1])
    if (prior_migrated | set(migrated)) & carried or set(migrated) & gone:
        raise ValueError('migrated finding cannot be carried or both current and gone')
    if any((key not in migrated) != (key in gone) for key in prior_migrated):
        raise ValueError('predecessor migrated finding not accounted as gone')
    expected = set()
    previous_id = ''
    for record in records:
        if (not isinstance(record, dict) or set(record) != {'id', 'kind', 'target_key', 'outcome', 'reason', 'observation'} or
                not isinstance(record['id'], str) or ID.fullmatch(record['id']) is None or record['id'] <= previous_id or
                record['kind'] not in ('relation', 'provision_effect') or not document_key(record['target_key'])):
            raise ValueError('invalid knowledge report record')
        previous_id = record['id']
        observed.add(record['target_key'])
        if record['outcome'] in ('applied', 'redundant'):
            if record['reason'] is not None or record['observation'] is not None:
                raise ValueError('non-stale record has observation')
            continue
        observation = record['observation']
        if record['outcome'] != 'stale' or not isinstance(record['reason'], str) or not isinstance(observation, dict) or set(observation) != {'entry', 'state'}:
            raise ValueError('invalid stale record')
        entry_data = json.dumps(observation['entry'], ensure_ascii=False, separators=(',', ':')).encode()
        state_data = json.dumps(observation['state'], ensure_ascii=False, separators=(',', ':')).encode()
        entry, _ = validated_observation(entry_data, state_data)
        if entry[0] != record['id'] or entry[1] != record['kind'] or entry[2] != record['target_key']:
            raise ValueError('stale entry identity differs from report')
        row = ['build', record['target_key'], 'knowledge_stale', record['id'] + ':' + record['reason']]
        key, fingerprint = knowledge_stale_hashes(entry_data, state_data, row)
        if key in expected or gaps.get(key) != row:
            raise ValueError('stale report and gap differ')
        finding = migrated.get(key)
        subject = {'type': 'stage_item', 'fields': row[:2]}
        if (not isinstance(finding, dict) or finding.get('subject') != subject or finding.get('discriminator') != row[3] or
                finding.get('fingerprint') != fingerprint or type(finding.get('semantics')) is not int or finding['semantics'] != 2 or
                finding.get('severity') != severity or finding.get('carried') is not False or finding.get('status') not in ('open', 'accepted')):
            raise ValueError('stale report and finding differ')
        expected.add(key)
    if set(gaps) != expected or set(migrated) != expected:
        raise ValueError('stale report, gaps and findings are not a bijection')
    detectors = findings.get('detectors')
    counts = detectors.get('knowledge_stale') if isinstance(detectors, dict) else None
    if (not isinstance(counts, dict) or set(counts) != {'complete', 'severity', 'observed', 'not_observable', 'excluded'} or
            counts['complete'] is not True or counts['severity'] != severity or
            any(type(counts[field]) is not int for field in ('observed', 'not_observable', 'excluded')) or
            counts['observed'] != len(observed) or counts['not_observable'] != 0 or counts['excluded'] != 0):
        raise ValueError('invalid migrated detector coverage')
