import base64
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

from .deploy_embedding_active import active_registry
from .deploy_embedding_module import decode_module, encode_module, parse_module
from .deploy_embedding_pairs import check_files, load
from .embedding_registry_test_support import CASES, ECHOES, RegistryAssertions, case_files, edited, registry_files


def module_of(payload):
    return b'DATA = "' + base64.b64encode(payload) + b'"\n'


class EmbeddingRegistryTest(RegistryAssertions, unittest.TestCase):
    def test_shared_documents(self):
        ran = 0
        for case in CASES['documents']:
            if 'entries' in case:
                self.assertIn(case['reason'], ('file_name', 'file_type'))
                continue
            ran += 1
            with self.subTest(case=case['name']):
                files = case_files(case)
                self.require_document(case, parse_module, encode_module(files))
                for reverse in (False, True):
                    self.require_document(case, load, {name: files[name] for name in sorted(files, reverse=reverse)})
        self.assertGreater(ran, 200)

    def test_files_are_checked_in_name_order(self):
        for entries, reason in (([('a.json', False), ('b.txt', True)], 'file_type'),
                                ([('a.txt', True), ('b.json', False)], 'file_name')):
            for listed in (entries, entries[::-1]):
                with self.subTest(entries=listed):
                    self.require_reason(reason, check_files, listed)

    def test_shared_questions(self):
        self.require_questions(lambda files: parse_module(encode_module(files)))

    def test_errors_cut_echoed_values(self):
        for name, registry, old, new, reason in ECHOES:
            with self.subTest(case=name):
                self.require_reason(reason, load, edited(registry_files(registry), 'compatibility.json', old, new))
        files = registry_files('unadmitted')
        for name, reason in (('\n' + 'a' * 200_000, 'file_name'), ('a' * 200_000 + '.json', 'json')):
            with self.subTest(length=len(name), reason=reason):
                self.require_reason(reason, load, {**files, name: b''})

    def test_stack_exhaustion_is_a_json_failure(self):
        files = registry_files('unadmitted')
        for text in ('[' * 500_000, '{"a":' * 150_000, '[' * 500_000 + ']' * 500_000):
            with self.subTest(text=text[:8]):
                self.require_reason('json', load, {**files, 'compatibility.json': text.encode()})

    def test_the_updater_reads_its_own_module_once(self):
        registry = active_registry()
        self.require_bridge(registry)
        self.assertIs(active_registry(), registry)

    def test_the_updater_reads_a_bounded_module(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'deploy_embedding_registry.py'
            with mock.patch('updater.deploy_embedding_active.__file__', str(path)), \
                    mock.patch('updater.deploy_embedding_active.parse_module', side_effect=len) as parse:
                path.write_bytes(bytes(4194304))
                self.assertEqual(active_registry.__wrapped__(), 4194304)
                path.write_bytes(bytes(4194305))
                with self.assertRaisesRegex(ValueError, '^embedding registry module too large$'):
                    active_registry.__wrapped__()
                self.assertEqual(parse.call_count, 1)

    def test_the_registry_is_immutable(self):
        registry = load(registry_files('admitted'))
        for name in ('revision', 'service', 'writer', '_pairs', '_classes', 'other'):
            with self.subTest(name=name), self.assertRaises(AttributeError):
                setattr(registry, name, None)
            with self.subTest(deleted=name), self.assertRaises(AttributeError):
                delattr(registry, name)
        for index in (registry._pairs, registry._classes):
            with self.assertRaises(TypeError):
                index[('0' * 64, '0' * 64)] = registry.service
            with self.assertRaises(TypeError):
                del index[registry.service.hashes]
        for value, name in ((registry.service, 'hashes'), (registry.service.document, 'language')):
            with self.assertRaises(AttributeError):
                setattr(value, name, '')
        self.assertTrue(registry.service_accepts(registry.writer.hashes))

    def test_an_empty_registry_question_accepts_nothing(self):
        registry = active_registry()
        for hashes in (('', ''), ('0' * 64, '0' * 64)):
            self.assertIsNone(registry.lookup(hashes))
            self.assertFalse(registry.service_accepts(hashes))
            self.assertFalse(registry.in_one_approved_class(hashes, hashes))


class EmbeddingModuleTest(unittest.TestCase):
    def setUp(self):
        self.files = registry_files('unadmitted')
        self.raw = encode_module(self.files)

    def test_round_trip_keeps_exact_bytes(self):
        self.assertEqual(decode_module(self.raw), self.files)
        self.assertRegex(self.raw, rb'\ADATA = "[A-Za-z0-9+/]+={0,2}"\n\Z')

    def test_a_target_module_is_parsed_without_being_executed(self):
        with tempfile.TemporaryDirectory() as directory:
            marker = Path(directory) / 'executed'
            call = b'open(%s, "w").close()' % json.dumps(str(marker)).encode()
            before = set(sys.modules)
            for hostile in (call + b'\n' + self.raw, self.raw + call + b'\n', self.raw[:-1] + b'; ' + call + b'\n',
                            b'DATA = ' + call + b'\n', b'DATA = "" if ' + call + b' else ""\n'):
                with self.subTest(module=hostile[:16]), self.assertRaises(ValueError):
                    parse_module(hostile)
            self.assertFalse(marker.exists())
            self.assertEqual({name for name in set(sys.modules) - before if 'embedding' in name}, set())

    def test_only_the_canonical_module_is_accepted(self):
        payload = base64.b64decode(self.raw[8:-2])
        listed = json.loads(payload)
        first = next(iter(listed))
        padded = next(raw for raw in (encode_module({'a.json': b'x' * size}) for size in range(3))
                      if raw.endswith(b'="\n'))
        altered = {
            'empty': b'',
            'no assignment': self.raw[8:-2],
            'no final newline': self.raw[:-1],
            'two final newlines': self.raw + b'\n',
            'carriage return': self.raw[:-1] + b'\r\n',
            'byte order mark': b'\xef\xbb\xbf' + self.raw,
            'comment': b'# x\n' + self.raw,
            'second assignment': self.raw + self.raw,
            'other name': self.raw.replace(b'DATA', b'data', 1),
            'other spacing': self.raw.replace(b' = ', b'=', 1),
            'single quotes': self.raw.replace(b'"', b"'"),
            'bytes literal': self.raw.replace(b'"', b'b"', 1),
            'missing padding': padded.replace(b'=="', b'"').replace(b'="', b'"'),
            'line break inside': self.raw[:40] + b'\\\n' + self.raw[40:],
            'not JSON': module_of(b'{'),
            'invalid UTF-8': module_of(b'{"\xff":""}'),
            'array': module_of(b'[]'),
            'array of names': module_of(json.dumps([first]).encode()),
            'number value': module_of(b'{"a.json":1}'),
            'null value': module_of(b'{"a.json":null}'),
            'nested value': module_of(b'{"a.json":{"a.json":""}}'),
            'spaced JSON': module_of(json.dumps(listed).encode()),
            'escaped name': module_of(payload.replace(b'.json', b'\\u002ejson', 1)),
            'other order': module_of(json.dumps(dict(reversed(list(listed.items()))), separators=(',', ':')).encode()),
            'repeated name': module_of(b'{"%s":"",' % first.encode() + payload[1:]),
            'trailing data': module_of(payload + b'\n'),
            'unpadded value': module_of(b'{"a.json":"eA"}'),
            'loose trailing bits': module_of(b'{"a.json":"eB=="}'),
            'URL-safe value': module_of(b'{"a.json":"__8="}'),
            'space in value': module_of(b'{"a.json":"eA= ="}'),
            'non-ASCII value': module_of('{"a.json":"é"}'.encode()),
        }
        for name, raw in altered.items():
            with self.subTest(module=name):
                self.assertNotEqual(raw, self.raw)
                with self.assertRaisesRegex(ValueError, '^invalid embedding registry module$'):
                    decode_module(raw)

    def test_paths_and_unexpected_files_are_refused(self):
        report = self.files['document-reference.json']
        for name in ('../compatibility.json', '/etc/compatibility.json', 'recipes/a.json', 'a.py', ''):
            with self.subTest(name=name), self.assertRaises(ValueError) as caught:
                parse_module(encode_module({**self.files, name: report}))
            self.assertEqual(caught.exception.reason, 'file_name')
        with self.assertRaisesRegex(ValueError, '^invalid embedding registry module$'):
            parse_module(encode_module({**self.files, '\ud800.json': report}))

    def test_size_is_bounded_before_parsing(self):
        for size, message in ((4194304, 'invalid embedding registry module'),
                              (4194305, 'embedding registry module too large')):
            with self.subTest(size=size), self.assertRaisesRegex(ValueError, '^' + message + '$'):
                decode_module(bytes(size))


if __name__ == '__main__':
    unittest.main()
