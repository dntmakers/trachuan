import re
from dataclasses import dataclass

from corpus_gap_coverage import VerifiedPredecessorFindings
from corpus_gap_policy import check_gap_policy
from gap_profile import DETECTORS, DETECTOR_HASHES, RECIPE_HASHES


HASH = re.compile(r'sha256:[0-9a-f]{64}\Z')
ID = re.compile(r'[a-z0-9][a-z0-9-]{2,63}\Z')
HISTORICAL = {
    '53c5f4b2ba02ce3ffa7c98ec15b4efa4ba9878047f8af85d9ed41bdfdd639534': False,
    '26b1fc88be8a44fd4c63d51ce161794681e3fa8534530c95def3c56e5569e3f9': True,
}


@dataclass(frozen=True)
class VerifiedFindingPredecessor(VerifiedPredecessorFindings):
    schema: int
    release: str
    registry_sha256: str
    mode: str
    evidence_recipe_sha256: str
    findings_sha256: str


def profile(mode, registry, recipe):
    if (mode not in ('observe', 'enforce') or registry != DETECTOR_HASHES[mode] or recipe != RECIPE_HASHES[mode]):
        raise ValueError('invalid reviewed gap profile')
    specs = {item['id']: dict(item) for item in DETECTORS}
    specs['knowledge_stale']['severity'] = 'blocking' if mode == 'enforce' else 'review'
    return specs


def predecessor_profile(previous):
    if (type(previous.schema) is not int or not isinstance(previous.findings, list) or
            any(not isinstance(getattr(previous, field), str) for field in
                ('release', 'registry_sha256', 'mode', 'evidence_recipe_sha256', 'findings_sha256'))):
        raise ValueError('verified predecessor findings required')
    if previous.schema == 0:
        if previous.findings or previous.registry_sha256 != '' or previous.mode != '' or previous.evidence_recipe_sha256 != '':
            raise ValueError('invalid signed predecessor absence')
        return {}
    if previous.schema == 3:
        return profile(previous.mode, previous.registry_sha256, previous.evidence_recipe_sha256)
    if previous.schema != 2 or previous.mode != '' or previous.evidence_recipe_sha256 != '':
        raise ValueError('invalid historical predecessor profile')
    included = HISTORICAL.get(previous.registry_sha256)
    if included is None:
        raise ValueError('unknown historical predecessor profile')
    return {item['id']: dict(item) for item in DETECTORS if item['id'] != 'knowledge_stale' and
            (included or item['id'] not in ('ocr_label_item_outside_labels', 'tree_transcription_divergence'))}


def key_list(value):
    if (not isinstance(value, list) or any(not isinstance(key, str) or HASH.fullmatch(key) is None for key in value) or
            value != sorted(set(value))):
        raise ValueError('invalid finding key list')
    return set(value)


def decision_shape(value):
    from corpus_previous import release_key
    if (not isinstance(value, dict) or set(value) != {'id', 'key', 'fingerprint', 'semantics', 'first_rel'} or
            not isinstance(value['id'], str) or ID.fullmatch(value['id']) is None or
            any(not isinstance(value[field], str) or HASH.fullmatch(value[field]) is None for field in ('key', 'fingerprint')) or
            type(value['semantics']) is not int or not 1 <= value['semantics'] <= 2**63 - 1):
        raise ValueError('invalid frozen decision')
    release_key(value['first_rel'])


def decision_identity(value):
    return value['key'], value['fingerprint'], value['semantics'], value['first_rel']


def decode_finding_review(data, base, previous_rel):
    from corpus_evidence import check_findings
    from corpus_gap_wire import predecessor_json
    findings = predecessor_json(data)
    if not isinstance(findings, dict) or type(findings.get('schema')) is not int or findings['schema'] != 3:
        raise ValueError('finding review requires schema 3')
    check_findings(findings, base, previous_rel)
    return findings


def verify_finding_review(findings, previous, decisions):
    from corpus_previous import finding_shape, release_key
    if not isinstance(previous, VerifiedFindingPredecessor):
        raise ValueError('verified predecessor required')
    if not isinstance(findings, dict) or type(findings.get('schema')) is not int or findings['schema'] != 3:
        raise ValueError('schema 3 findings required')
    bindings = findings.get('bindings')
    if not isinstance(bindings, dict):
        raise ValueError('missing finding bindings')
    rel = bindings.get('rel')
    current_key = release_key(rel)
    mode = check_gap_policy(findings.get('gap_policy'))['knowledge_stale']
    registry = bindings.get('detector_registry_sha256')
    recipe = bindings.get('evidence_recipe_sha256')
    if not isinstance(registry, str) or not registry.startswith('sha256:') or not isinstance(recipe, str) or not recipe.startswith('sha256:'):
        raise ValueError('invalid profile bindings')
    specs = profile(mode, registry.removeprefix('sha256:'), recipe.removeprefix('sha256:'))
    prior_specs = predecessor_profile(previous)
    if previous.schema == 0:
        if previous.findings_sha256 != 'none':
            raise ValueError('invalid absent predecessor digest')
        predecessor_hash = 'none'
    else:
        if not isinstance(previous.findings_sha256, str) or re.fullmatch(r'[0-9a-f]{64}', previous.findings_sha256) is None:
            raise ValueError('invalid verified predecessor digest')
        predecessor_hash = 'sha256:' + previous.findings_sha256
    if bindings.get('predecessor_rel') != previous.release or bindings.get('predecessor_findings_sha256') != predecessor_hash:
        raise ValueError('finding predecessor differs from verified proof')
    if previous.release == 'none':
        if previous.schema != 0:
            raise ValueError('invalid absent predecessor')
    elif release_key(previous.release) >= current_key:
        raise ValueError('predecessor must precede current release')
    counts = findings.get('detectors')
    if not isinstance(counts, dict) or set(counts) != set(specs):
        raise ValueError('invalid detector coverage set')
    for name, count in counts.items():
        if (not isinstance(count, dict) or set(count) != {'complete', 'severity', 'observed', 'not_observable', 'excluded'} or
                count['complete'] is not True or count['severity'] != specs[name]['severity'] or
                any(type(count[field]) is not int or not 0 <= count[field] <= 2**63 - 1 for field in ('observed', 'not_observable', 'excluded'))):
            raise ValueError('invalid detector coverage count')
    prior = {}
    for item in previous.findings:
        if not isinstance(item, dict) or not isinstance(item.get('detector'), str) or item['detector'] not in prior_specs:
            raise ValueError('unknown predecessor detector')
        finding_shape(item, prior_specs[item['detector']], previous.release, previous.schema)
        if item['carried'] and release_key(item['first_rel']) >= release_key(previous.release):
            raise ValueError('invalid prior carried occurrence')
        if item['key'] in prior:
            raise ValueError('duplicate predecessor key')
        prior[item['key']] = item
    if not isinstance(decisions, list) or len(decisions) > 20000:
        raise ValueError('invalid frozen decisions')
    decision_by_identity = {}
    previous_id = ''
    for decision in decisions:
        decision_shape(decision)
        identity = decision_identity(decision)
        if decision['id'] <= previous_id or identity in decision_by_identity:
            raise ValueError('duplicate or unsorted frozen decision')
        previous_id = decision['id']
        decision_by_identity[identity] = decision
    current = findings.get('findings')
    if not isinstance(current, list):
        raise ValueError('invalid findings list')
    new, gone, carried = (key_list(findings.get(field)) for field in ('new', 'gone', 'carried'))
    seen, expected_new, expected_carried, used = {}, set(), set(), set()
    for item in current:
        if not isinstance(item, dict) or not isinstance(item.get('detector'), str) or item['detector'] not in specs:
            raise ValueError('unknown current detector')
        finding_shape(item, specs[item['detector']], rel, 3)
        key = item['key']
        if key in seen:
            raise ValueError('duplicate current finding')
        seen[key] = item
        old = prior.get(key)
        if item['carried']:
            if old is None or item['detector'] == 'knowledge_stale' or any(item[field] != old[field] for field in ('fingerprint', 'semantics', 'first_rel')):
                raise ValueError('carried finding differs from predecessor')
            expected_carried.add(key)
        else:
            inherited = old is not None and item['fingerprint'] == old['fingerprint'] and item['semantics'] == old['semantics']
            expected_rel = old['first_rel'] if inherited else rel
            if item['first_rel'] != expected_rel:
                raise ValueError('finding occurrence differs from predecessor')
            if expected_rel == rel:
                expected_new.add(key)
        identity = decision_identity(item)
        matched = decision_by_identity.get(identity)
        if item['status'] != ('accepted' if matched is not None else 'open'):
            raise ValueError('finding status differs from frozen decision')
        if matched is not None:
            used.add(matched['id'])
    expected_gone = set(prior) - set(seen)
    if new != expected_new or carried != expected_carried or gone != expected_gone:
        raise ValueError('finding predecessor accounting differs')
    unmatched = findings.get('unmatched')
    if not isinstance(unmatched, list):
        raise ValueError('invalid unmatched decisions')
    for decision in unmatched:
        decision_shape(decision)
    if unmatched != [decision for decision in decisions if decision['id'] not in used]:
        raise ValueError('unmatched decisions differ')
