from pathlib import Path

from .deploy_io import parse_json


ROOT = Path(__file__).resolve().parents[3]
RECIPES = ROOT / 'internal/embedding/recipes'
CASES = parse_json((ROOT / 'internal/embedding/testdata/registry-cases.json').read_text(encoding='utf-8'))
LONG = 'a' * 200_000
REFERENCE = ('13a832d5b076a4ecac77ea73c35c5fae8fe735c7aa2763c6b74dfef65d14d5ec',
             '63ac35af615196ceda67fda05fb5abdbfd30128ef7275899f4cf621fcaed333c')
CANDIDATE = ('9b33033e9ce96afe73fe0e709a4937e6734f4fe082fefd732ee0076323d19351',
             '7c6ed8c0bceeb7f0ef7e88d368bc7b354939f781bea119c1825dc1270dfda886')
ECHOES = (
    ('invalid pair ID', 'unadmitted', '"id":"reference"', '"id":"' + LONG + '\\n"', 'pair_id'),
    ('pair ID with a missing report', 'unadmitted', '"id":"reference","document_hash":"',
     '"id":"' + LONG + '","document_hash":"g', 'digest'),
    ('unknown service pair', 'unadmitted', '"service_pair":"reference"', '"service_pair":"' + LONG + '\\n"',
     'unknown_pair'),
    ('proof side', 'admitted', '"side":"document"', '"side":"' + LONG + '\\n"', 'proof_surplus'),
    ('proof platform', 'document-only', '"platform":"darwin-arm64"', '"platform":"' + LONG + '\\n"', 'proof_surplus'),
    ('control bytes', 'unadmitted', '"id":"reference"', '"id":"' + '\\u0001' * 25_000 + '"', 'pair_id'),
    ('delete character', 'unadmitted', '"id":"reference"', '"id":"\x7f"', 'pair_id'),
    ('astral characters', 'unadmitted', '"id":"reference"', '"id":"' + '\U0001F600' * 1000 + '"', 'pair_id'),
    ('unknown field', 'unadmitted', '"version":1', '"' + LONG + '":1', 'fields'),
    ('long integer', 'unadmitted', '"revision":1', '"revision":' + '9' * 200_000, 'integer'),
)


def registry_files(name):
    return {file: CASES['files'][text].encode() for file, text in CASES['registries'][name].items()}


def edited(files, file, old, new):
    text = files[file].decode()
    if text.count(old) != 1:
        raise AssertionError('edit of %s does not match once: %.80r' % (file, old))
    return dict(files, **{file: text.replace(old, new).encode()})


def case_files(case):
    files = registry_files(case['registry'])
    for edit in case.get('edits', ()):
        files = edited(files, edit['file'], edit['old'], edit['new'])
    files.update((file, CASES['files'][text].encode()) for file, text in case.get('add', {}).items())
    for file in case.get('remove', ()):
        del files[file]
    if 'pad' in case:
        files[case['pad']['file']] = files[case['pad']['file']].ljust(case['pad']['size'])
    files.update((file, bytes.fromhex(data)) for file, data in case.get('hex', {}).items())
    return files


class RegistryAssertions:
    def require_reason(self, reason, load, *args):
        with self.assertRaises(ValueError) as caught:
            load(*args)
        self.assertEqual(getattr(caught.exception, 'reason', None), reason, caught.exception)
        message = str(caught.exception)
        self.assertLessEqual(len(message), 512)
        self.assertRegex(message, r'\A[ -~]+\Z')

    def require_document(self, case, load, *args):
        if not case['valid']:
            self.require_reason(case['reason'], load, *args)
            return
        registry = load(*args)
        self.assertEqual((registry.service.id, registry.writer.id), (case['service_pair'], case['writer_pair']))

    def require_questions(self, load):
        self.assertTrue(CASES['questions'])
        for case in CASES['questions']:
            with self.subTest(case=case['name']):
                registry = load(registry_files(case['registry']))
                first, second = ((case[side]['document_hash'], case[side]['query_hash'])
                                 for side in ('first', 'second'))
                for side, hashes in (('first', first), ('second', second)):
                    pair = registry.lookup(hashes)
                    self.assertIs(pair is not None, case[side + '_readable'])
                    if pair is not None:
                        self.assertEqual(pair.hashes, hashes)
                    self.assertIs(registry.service_accepts(hashes), case[side + '_served'])
                self.assertIs(registry.in_one_approved_class(first, second), case['in_one_approved_class'])
                self.assertIs(registry.in_one_approved_class(second, first), case['in_one_approved_class'])

    def require_bridge(self, registry):
        self.assertEqual(registry.revision, 1)
        reference, candidate = registry.lookup(REFERENCE), registry.lookup(CANDIDATE)
        self.assertEqual((reference.id, reference.document.language, reference.query.language),
                         ('python-3-14-10_go-1-27-3', 'python 3.14.10', 'go 1.27.3'))
        self.assertEqual((candidate.id, candidate.document.language, candidate.query.language),
                         ('python-3-14-11_go-1-27-5', 'python 3.14.11', 'go 1.27.5'))
        self.assertEqual((registry.service, registry.writer), (reference, reference))
        self.assertTrue(registry.service_accepts(REFERENCE))
        self.assertFalse(registry.service_accepts(CANDIDATE))
        self.assertFalse(registry.in_one_approved_class(REFERENCE, CANDIDATE))
        for crossed in ((REFERENCE[0], CANDIDATE[1]), (CANDIDATE[0], REFERENCE[1])):
            self.assertIsNone(registry.lookup(crossed))
            self.assertFalse(registry.service_accepts(crossed))
            self.assertFalse(registry.in_one_approved_class(crossed, crossed))
