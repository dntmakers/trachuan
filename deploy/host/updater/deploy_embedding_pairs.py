import hashlib
import json
import re
from types import MappingProxyType
from typing import NamedTuple


REGISTRY = 'compatibility.json'
FILE_LIMIT = 1024 * 1024
MAX_DEPTH = 64
MAX_INTEGER = 2 ** 63 - 1
MAX_ECHO = 80

FILE_NAME = re.compile(r'[A-Za-z0-9][A-Za-z0-9._-]*\.json')
PAIR_ID = re.compile(r'[A-Za-z0-9_-]+')
DIGEST = re.compile(r'[0-9a-f]{64}')
INTEGER = re.compile(r'-?[0-9]{1,19}')
TEXT = re.compile(r'[!-~]+')
COMPONENT = re.compile(r'[!-~]+ [!-~]+')
LANGUAGE = re.compile(r'([a-z]+ (?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))\.(?:0|[1-9][0-9]*)')

REPORT = (('model', str), ('revision', str), ('resolved_revision', str), ('tokenizer_revision', str),
          ('tokenizer_sha256', str), ('weights_sha256', str), ('dimensions', int), ('pooling', str),
          ('normalization', str), ('input', str), ('runtime', str), ('backend', str), ('precision', str),
          ('token_cap', int), ('special_tokens', bool), ('truncation', bool), ('language', str),
          ('tokenizer_library', str), ('runtime_library', str))
PAIR = (('id', str), ('document_hash', str), ('query_hash', str))
PROOF = (('side', str), ('platform', str), ('sha256', str))
MEMBER = (('pair', str), ('proofs', [PROOF]))
CLASS = (('reference', str), ('fixture_sha256', str), ('members', [MEMBER]))
ROOT = (('version', int), ('revision', int), ('service_pair', str), ('writer_pair', str), ('pairs', [PAIR]),
        ('classes', [CLASS]))
REPORT_PATTERNS = (('model', TEXT, 'report_text'), ('revision', TEXT, 'report_text'),
                   ('resolved_revision', TEXT, 'report_text'), ('tokenizer_revision', TEXT, 'report_text'),
                   ('tokenizer_sha256', DIGEST, 'digest'), ('weights_sha256', DIGEST, 'digest'),
                   ('language', COMPONENT, 'report_component'), ('tokenizer_library', COMPONENT, 'report_component'),
                   ('runtime_library', COMPONENT, 'report_component'))
FIXED = {'pooling': 'cls', 'normalization': 'l2-float32', 'input': 'raw', 'special_tokens': True, 'truncation': False}
SIDES = (('document', 'torch-mps', 'fp16'), ('query', 'onnxruntime-cpu', 'int8'))
SHARED = ('model', 'resolved_revision', 'tokenizer_sha256', 'pooling', 'normalization', 'dimensions')

Report = NamedTuple('Report', REPORT)


class Number(NamedTuple):
    text: str


class Pair(NamedTuple):
    id: str
    document: Report
    query: Report
    hashes: tuple


class RegistryError(ValueError):
    def __init__(self, reason, detail):
        super().__init__(reason + ': ' + detail)
        self.reason = reason


class Registry:
    __slots__ = ('revision', 'service', 'writer', '_pairs', '_classes')

    def __init__(self, revision, service, writer, pairs, classes):
        for name, value in (('revision', revision), ('service', service), ('writer', writer),
                            ('_pairs', MappingProxyType(pairs)), ('_classes', MappingProxyType(classes))):
            object.__setattr__(self, name, value)

    def __setattr__(self, name, value):
        raise AttributeError('the embedding registry is immutable')

    def __delattr__(self, name):
        raise AttributeError('the embedding registry is immutable')

    def lookup(self, hashes):
        return self._pairs.get(hashes)

    def service_accepts(self, stored):
        return self.lookup(stored) is not None and (
            stored == self.service.hashes or self.in_one_approved_class(stored, self.service.hashes))

    def in_one_approved_class(self, first, second):
        reference = self._classes.get(first)
        return reference is not None and reference == self._classes.get(second)


def quoted(value):
    escaped = ascii(value[:MAX_ECHO])
    if len(value) <= MAX_ECHO and len(escaped) <= MAX_ECHO + 2:
        return escaped
    return escaped[:MAX_ECHO + 1] + '...'


def check_files(entries):
    names = set()
    for name, regular in sorted(entries):
        if not FILE_NAME.fullmatch(name):
            raise RegistryError('file_name', quoted(name))
        if not regular:
            raise RegistryError('file_type', quoted(name) + ' is not a regular file')
        names.add(name)
    if REGISTRY not in names:
        raise RegistryError('missing_registry', REGISTRY + ' is absent')


def parse_exact(raw):
    def unique(pairs):
        fields = dict(pairs)
        if len(fields) != len(pairs):
            raise ValueError('duplicate key')
        return fields

    def refuse(value):
        raise ValueError('invalid constant')

    value = json.loads(raw.decode('utf-8'), object_pairs_hook=unique, parse_int=Number, parse_float=Number,
                       parse_constant=refuse)
    pending = [(value, 0)]
    while pending:
        item, depth = pending.pop()
        if depth > MAX_DEPTH:
            raise ValueError('nesting limit')
        if isinstance(item, str):
            item.encode('utf-8')
        elif isinstance(item, list):
            pending.extend((child, depth + 1) for child in item)
        elif isinstance(item, dict):
            for key, child in item.items():
                key.encode('utf-8')
                pending.append((child, depth + 1))
    return value


def closed(value, schema, where):
    if value is None:
        raise RegistryError('null', where + ' is null')
    if isinstance(schema, tuple):
        if not isinstance(value, dict):
            raise RegistryError('type', where + ' is not an object')
        if len(value) != len(schema):
            raise RegistryError('fields', '%s has %d fields, want %d' % (where, len(value), len(schema)))
        fields = {}
        for name, kind in schema:
            if name not in value:
                raise RegistryError('fields', '%s lacks %s' % (where, name))
            fields[name] = closed(value[name], kind, name)
        return fields
    if isinstance(schema, list):
        if not isinstance(value, list):
            raise RegistryError('type', where + ' is not an array')
        return [closed(item, schema[0], '%s item %d' % (where, index)) for index, item in enumerate(value)]
    if schema is int:
        if (not isinstance(value, Number) or not INTEGER.fullmatch(value.text)
                or not -MAX_INTEGER - 1 <= int(value.text) <= MAX_INTEGER):
            raise RegistryError('integer', where + ' is not an integer within signed 64 bits')
        return int(value.text)
    if not isinstance(value, schema):
        raise RegistryError('type', '%s is not %s' % (where, 'text' if schema is str else 'a boolean'))
    return value


def decode(name, raw, schema):
    if len(raw) > FILE_LIMIT:
        raise RegistryError('file_size', '%s exceeds %d bytes' % (quoted(name), FILE_LIMIT))
    try:
        value = parse_exact(raw)
    except (ValueError, RecursionError) as error:
        raise RegistryError('json', quoted(name) + ' is not exact JSON') from error
    return closed(value, schema, quoted(name))


def check_digest(name, value):
    if not DIGEST.fullmatch(value):
        raise RegistryError('digest', '%s %s is not 64 lowercase hexadecimal digits' % (name, quoted(value)))


def read_registry(raw):
    document = decode(REGISTRY, raw, ROOT)
    if document['version'] != 1:
        raise RegistryError('version', '%d is not 1' % document['version'])
    if document['revision'] < 1:
        raise RegistryError('revision', '%d is not positive' % document['revision'])
    if not document['pairs']:
        raise RegistryError('no_pairs', 'pairs is empty')
    return document


def read_report(name, raw):
    fields = decode(name, raw, REPORT)
    where = quoted(name)
    for field, pattern, reason in REPORT_PATTERNS:
        if not pattern.fullmatch(fields[field]):
            raise RegistryError(reason, '%s: %s is %s' % (where, field, quoted(fields[field])))
    if fields['dimensions'] < 1 or fields['token_cap'] < 1:
        raise RegistryError('report_number', where + ': dimensions and token_cap must be positive')
    if any(fields[field] != value for field, value in FIXED.items()):
        raise RegistryError('report_fixed', where + ': a fixed field differs from the report contract')
    if (fields['runtime'], fields['backend'], fields['precision']) not in SIDES:
        raise RegistryError('report_runtime', where + ': runtime, backend and precision name no side')
    encoded = json.dumps(fields, ensure_ascii=False, separators=(',', ':')).encode()
    return hashlib.sha256(encoded).hexdigest(), Report(**fields)


def read_reports(files):
    reports = {}
    for name in sorted(files):
        if name == REGISTRY:
            continue
        digest, report = read_report(name, files[name])
        if digest in reports:
            raise RegistryError('ambiguous_report', '%s repeats digest %s' % (quoted(name), digest))
        reports[digest] = report
    return reports


def side_report(reports, side, digest):
    check_digest(side + '_hash', digest)
    if digest not in reports:
        raise RegistryError('no_report', '%s digest %s' % (side, digest))
    if reports[digest].runtime != side:
        raise RegistryError('report_side', 'digest %s is not a %s report' % (digest, side))
    return reports[digest]


def resolve_pairs(listed, reports):
    by_id, folded, owners, used = {}, set(), {}, set()
    for item in listed:
        name = item['id']
        if not PAIR_ID.fullmatch(name):
            raise RegistryError('pair_id', quoted(name) + ' has other characters than letters, digits, - and _')
        if name.lower() in folded:
            raise RegistryError('repeated_pair_id', quoted(name))
        folded.add(name.lower())
        hashes = (item['document_hash'], item['query_hash'])
        document, query = side_report(reports, 'document', hashes[0]), side_report(reports, 'query', hashes[1])
        if any(getattr(document, field) != getattr(query, field) for field in SHARED):
            raise RegistryError('shared_fields', 'the reports of pair %s disagree' % quoted(name))
        if hashes in owners:
            raise RegistryError('repeated_digest_pair', '%s and %s' % (quoted(owners[hashes]), quoted(name)))
        owners[hashes] = name
        by_id[name] = Pair(name, document, query, hashes)
        used.update(hashes)
    for digest in reports:
        if digest not in used:
            raise RegistryError('unused_report', 'no pair has digest ' + digest)
    return by_id


def select_pair(by_id, name, where):
    if name not in by_id:
        raise RegistryError('unknown_pair', '%s %s' % (where, quoted(name)))
    return by_id[name]


def resolve_classes(listed, by_id):
    classes = {}

    def claim(pair, reference):
        if pair.hashes in classes:
            raise RegistryError('class_overlap', 'pair %s appears twice' % quoted(pair.id))
        classes[pair.hashes] = reference.id

    for item in listed:
        reference = select_pair(by_id, item['reference'], 'class reference')
        claim(reference, reference)
        check_digest('fixture_sha256', item['fixture_sha256'])
        if not item['members']:
            raise RegistryError('no_members', 'class ' + quoted(reference.id))
        for listed_member in item['members']:
            member = select_pair(by_id, listed_member['pair'], 'class member')
            claim(member, reference)
            if not (patch_only(reference.document, member.document) and patch_only(reference.query, member.query)):
                raise RegistryError('language_patch', 'member %s differs by more' % quoted(member.id))
            check_proofs(reference, member, listed_member['proofs'])
    return classes


def patch_only(reference, member):
    if reference == member:
        return True
    lines = [LANGUAGE.fullmatch(report.language) for report in (reference, member)]
    return (None not in lines and lines[0][1] == lines[1][1]
            and member._replace(language=reference.language) == reference)


def check_proofs(reference, member, proofs):
    required = set()
    if reference.hashes[0] != member.hashes[0]:
        required.add(('document', 'darwin-arm64'))
    if reference.hashes[1] != member.hashes[1]:
        required.update((('query', 'darwin-arm64'), ('query', 'linux-arm64')))
    for proof in proofs:
        target = (proof['side'], proof['platform'])
        if target not in required:
            raise RegistryError('proof_surplus', 'side %s, platform %s' % (quoted(target[0]), quoted(target[1])))
        check_digest('proof sha256', proof['sha256'])
        required.remove(target)
    if required:
        raise RegistryError('proof_missing', '%d required proofs are absent' % len(required))


def load(files):
    check_files((name, True) for name in files)
    document = read_registry(files[REGISTRY])
    by_id = resolve_pairs(document['pairs'], read_reports(files))
    service = select_pair(by_id, document['service_pair'], 'service_pair')
    writer = select_pair(by_id, document['writer_pair'], 'writer_pair')
    classes = resolve_classes(document['classes'], by_id)
    return Registry(document['revision'], service, writer, {pair.hashes: pair for pair in by_id.values()}, classes)
