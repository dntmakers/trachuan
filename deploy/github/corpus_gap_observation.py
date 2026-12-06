import re
from datetime import date

from corpus_gap_policy import findings_hash
from corpus_gap_wire import predecessor_json, valid_anchor


HASH = re.compile(r'sha256:[0-9a-f]{64}\Z')
ID = re.compile(r'[a-z0-9][a-z0-9-]{2,63}\Z')
REASONS = {'document_absent', 'baseline', 'incomplete', 'anchor_absent', 'ambiguous',
           'contract', 'number_norm', 'text_source', 'text', 'heading', 'ancestors'}
EFFECT_KINDS = {'repeals', 'amends_supplements', 'replaces', 'suspends'}
RELATION_KINDS = EFFECT_KINDS | {'implements', 'guided_by', 'legal_basis', 'cites', 'references'}


def require_tuple(value, size):
    if not isinstance(value, list) or len(value) != size:
        raise ValueError('invalid observation tuple')
    return value


def string(value):
    if not isinstance(value, str):
        raise ValueError('invalid observation string')
    try:
        value.encode('utf-8')
    except UnicodeEncodeError as exc:
        raise ValueError('invalid observation Unicode') from exc
    return value


def digest(value):
    if not isinstance(value, str) or HASH.fullmatch(value) is None:
        raise ValueError('invalid observation hash')


def document_key(value):
    if not isinstance(value, str):
        return False
    try:
        value.encode('utf-8')
    except UnicodeEncodeError:
        return False
    return (value.startswith('vn:') and len(value) > 3 and
            not any(c.isspace() and c not in '\x1c\x1d\x1e\x1f' for c in value))


def anchor(value, written=False):
    if not isinstance(value, str) or not valid_anchor(value) or written and '~' in value:
        raise ValueError('invalid observation anchor')


def dependency(value):
    require_tuple(value, 5)
    string(value[0])
    string(value[1])
    digest(value[2])
    digest(value[3])
    if not isinstance(value[4], list):
        raise ValueError('invalid dependency ancestors')
    for ancestor in value[4]:
        require_tuple(ancestor, 2)
        anchor(ancestor[0], written=True)
        digest(ancestor[1])


def reviewed(value):
    require_tuple(value, 6)
    text = string(value[0])
    if re.fullmatch(r'[0-9]{4}-[0-9]{2}-[0-9]{2}', text) is None:
        raise ValueError('invalid review date')
    try:
        date(400 if text[:4] == '0000' else int(text[:4]), int(text[5:7]), int(text[8:]))
    except ValueError as exc:
        raise ValueError('invalid review date') from exc
    if value[1] not in ('owner', 'coordinator', 'primary'):
        raise ValueError('invalid review role')
    if value[2] == 'human':
        if value[3:] != [None, None, None]:
            raise ValueError('invalid human review')
    elif value[2] == 'model-adjudicated':
        batch, sample, total = value[3:]
        if (not isinstance(batch, str) or ID.fullmatch(batch) is None or type(sample) is not int or
                type(total) is not int or not 1 <= sample <= total or sample * 10 < total):
            raise ValueError('invalid model review')
    else:
        raise ValueError('invalid review method')


def validate_entry(entry):
    require_tuple(entry, 12)
    if not isinstance(entry[0], str) or ID.fullmatch(entry[0]) is None:
        raise ValueError('invalid entry id')
    if entry[1] not in ('relation', 'provision_effect'):
        raise ValueError('unknown entry kind')
    if not document_key(entry[2]) or not document_key(entry[4]) or entry[2] == entry[4]:
        raise ValueError('invalid entry document keys')
    anchor(entry[5], written=True)
    string(entry[6])
    if entry[1] == 'relation':
        if entry[3] is not None or entry[6] not in RELATION_KINDS:
            raise ValueError('invalid relation entry')
        require_tuple(entry[10], 1)
        string(entry[10][0])
    else:
        anchor(entry[3], written=True)
        if entry[6] not in EFFECT_KINDS:
            raise ValueError('invalid provision effect')
        dependency(entry[10])
    if not 10 <= len(string(entry[7])) <= 200:
        raise ValueError('invalid entry quote')
    if type(entry[8]) is not int or not 1 <= entry[8] <= 2**63 - 1:
        raise ValueError('invalid dependency contract')
    dependency(entry[9])
    reviewed(entry[11])


def observed_ancestors(value, actual):
    if not isinstance(value, list):
        raise ValueError('invalid observed ancestors')
    for item in value:
        require_tuple(item, 4)
        anchor(item[0])
        if item[1] == 'present':
            digest(item[2])
            if type(item[3]) is not bool:
                raise ValueError('invalid observed ambiguity')
        elif actual or item[1] not in ('document_absent', 'anchor_absent') or item[2:] != [None, None]:
            raise ValueError('invalid absent ancestor')


def validate_state(state, entry):
    require_tuple(state, 4)
    if state[0] != 'knowledge-stale-observation/1' or type(state[1]) is not int or state[1] != 1:
        raise ValueError('invalid observation contract')
    documents, provisions = state[2:]
    if not isinstance(documents, list) or not isinstance(provisions, list):
        raise ValueError('invalid observation lists')
    document_keys = []
    for doc in documents:
        require_tuple(doc, 6)
        if not document_key(doc[0]) or type(doc[5]) is not bool:
            raise ValueError('invalid observed document')
        if doc[1] == 'present':
            string(doc[2])
            string(doc[3])
            if type(doc[4]) is not bool:
                raise ValueError('invalid observed completeness')
        elif doc[1] != 'absent' or doc[2:5] != [None, None, None]:
            raise ValueError('invalid absent document')
        document_keys.append(doc[0])
    if document_keys != sorted(set(document_keys)) or set(document_keys) != {entry[2], entry[4]}:
        raise ValueError('incomplete observed documents')
    by_document = {doc[0]: doc for doc in documents}
    dependencies = {(entry[4], entry[5]): entry[9]}
    if entry[1] == 'provision_effect':
        dependencies[(entry[2], entry[3])] = entry[10]
    keys = []
    observed = {}
    def record_observation(key, value):
        if key in observed and observed[key] != value:
            raise ValueError('conflicting provision observations')
        observed[key] = value
    for provision in provisions:
        require_tuple(provision, 8)
        if not document_key(provision[0]):
            raise ValueError('invalid observed provision document')
        anchor(provision[1])
        if provision[2] == 'present':
            digest(provision[3])
            digest(provision[4])
            if type(provision[5]) is not bool:
                raise ValueError('invalid observed provision ambiguity')
            observed_ancestors(provision[6], True)
        elif provision[2] not in ('document_absent', 'anchor_absent') or provision[3:7] != [None, None, None, None]:
            raise ValueError('invalid absent provision')
        observed_ancestors(provision[7], False)
        key = (provision[0], provision[1])
        if key not in dependencies:
            raise ValueError('unexpected observed provision')
        absent = by_document[provision[0]][1] == 'absent'
        if absent != (provision[2] == 'document_absent'):
            raise ValueError('provision presence differs from document')
        declared = dependencies[key][4]
        if [ref[0] for ref in provision[7]] != [ref[0] for ref in declared]:
            raise ValueError('referenced ancestors differ from entry')
        actual = provision[6] or []
        actual_keys = [ref[0] for ref in actual]
        if len(actual_keys) != len(set(actual_keys)) or provision[1] in actual_keys:
            raise ValueError('invalid actual ancestry')
        record_observation(key, [provision[2], provision[4], provision[5]])
        for ref in actual + provision[7]:
            if absent != (ref[1] == 'document_absent'):
                raise ValueError('ancestor presence differs from document')
            record_observation((provision[0], ref[0]), ref[1:])
        keys.append(key)
    expected = {(entry[4], entry[5])}
    if entry[1] == 'provision_effect':
        expected.add((entry[2], entry[3]))
    if keys != sorted(set(keys)) or set(keys) != expected:
        raise ValueError('incomplete observed provisions')


def verify_gap_profile_binding(build, findings, run_policy, snapshot=None):
    from corpus_build_schema import validate_gap_contract
    validate_gap_contract({'gap_contract': build})
    if (not isinstance(findings, dict) or type(findings.get('schema')) is not int or findings['schema'] != 3 or
            findings.get('gap_policy') != build['gap_policy'] or run_policy != build['gap_policy']):
        raise ValueError('findings or run differs from build gap policy')
    bindings = findings.get('bindings')
    if (not isinstance(bindings, dict) or
            bindings.get('detector_registry_sha256') != 'sha256:' + build['detector_registry_sha256'] or
            bindings.get('evidence_recipe_sha256') != 'sha256:' + build['evidence_recipe_sha256']):
        raise ValueError('findings differ from build gap profile')
    if snapshot is not None:
        if (not isinstance(snapshot, dict) or snapshot.get('gap_policy') != build['gap_policy'] or
                snapshot.get('extract_record_contract') != 'detector-inputs/1' or
                not isinstance(snapshot.get('recipes'), dict) or
                snapshot['recipes'].get('evidence') != build['evidence_recipe_sha256']):
            raise ValueError('snapshot differs from build gap profile')


def validated_observation(entry_data, state_data):
    entry, state = predecessor_json(entry_data), predecessor_json(state_data)
    validate_entry(entry)
    validate_state(state, entry)
    return entry, state


def replay_stale_reason(entry, state):
    documents = {doc[0]: doc for doc in state[2]}
    provisions = {(provision[0], provision[1]): provision for provision in state[3]}
    acting, target = documents[entry[4]], documents[entry[2]]
    sides = [(acting, provisions[(entry[4], entry[5])], entry[9])]
    if entry[1] == 'provision_effect':
        sides.append((target, provisions[(entry[2], entry[3])], entry[10]))
    if any(doc[1] == 'absent' for doc in (acting, target)):
        return 'document_absent'
    if any(doc[5] for doc in (acting, target)):
        return 'baseline'
    if any(not doc[4] for doc, _, _ in sides):
        return 'incomplete'
    if any(provision[2] == 'anchor_absent' for _, provision, _ in sides):
        return 'anchor_absent'
    if any(provision[5] or any(ancestor[3] for ancestor in provision[6]) for _, provision, _ in sides):
        return 'ambiguous'
    if entry[8] != 1:
        return 'contract'
    if acting[2] != entry[9][0] or target[2] != entry[10][0]:
        return 'number_norm'
    for reason, differs in (
        ('text_source', lambda doc, provision, dependency: doc[3] != dependency[1]),
        ('text', lambda doc, provision, dependency: provision[3] != dependency[2]),
        ('heading', lambda doc, provision, dependency: provision[4] != dependency[3]),
        ('ancestors', lambda doc, provision, dependency: [[item[0], item[2]] for item in provision[6]] != dependency[4]),
    ):
        if any(differs(doc, provision, dependency) for doc, provision, dependency in sides):
            return reason
    return ''


def knowledge_stale_reason(entry_data, state_data):
    entry, state = validated_observation(entry_data, state_data)
    return replay_stale_reason(entry, state)


def knowledge_stale_hashes(entry_data, state_data, row):
    entry, state = validated_observation(entry_data, state_data)
    require_tuple(row, 4)
    if any(not isinstance(field, str) or '\x00' in field for field in row):
        raise ValueError('invalid gap row')
    if row[0] != 'build' or row[1] != entry[2] or row[2] != 'knowledge_stale' or row[3] not in {entry[0] + ':' + reason for reason in REASONS}:
        raise ValueError('gap row differs from entry')
    reason = replay_stale_reason(entry, state)
    if not reason or row[3] != entry[0] + ':' + reason:
        raise ValueError('stale reason differs from observation')
    return findings_hash([row[2], 'stage_item', row[:2], row[3]]), findings_hash(row + [entry, state])
