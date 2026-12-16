from repositories_test_support import enable_dual_policy as setUpModule

import copy
import tempfile
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch
import json
import unittest

from corpus_dump import check_row, require_verified_projection
from corpus_verified import require_verified
from corpus_test_support import recipe_fixture


class DumpProjectionTest(unittest.TestCase):
    def setUp(self):
        row, _ = recipe_fixture()
        self.projection = dict(country='vn', rel='20990102_1', schema_version=6,
                               recipes={name: row[name + '_recipe'] for name in ('dense', 'chunk', 'lexical', 'retrieval')})
        self.columns = ['singleton', 'country', 'rel', 'schema_version', 'dense_recipe', 'chunk_recipe',
                        'lexical_recipe', 'retrieval_recipe']
        self.values = ['t', 'vn', '20990102_1', '6'] + [json.dumps(self.projection['recipes'][name])
                      for name in ('dense', 'chunk', 'lexical', 'retrieval')]

    def script(self, columns=None, rows=None):
        columns = self.columns if columns is None else columns
        rows = [self.values] if rows is None else rows
        return 'COPY public.release (' + ', '.join(columns) + ') FROM stdin;\n' + '\n'.join('\t'.join(row) for row in rows) + '\n\\.\n'

    def test_dump_changed_between_hash_and_restore_is_refused(self):
        from corpus_test_support import write_fixture
        from corpus_verified import verify
        from upload_source import HeldFile
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary)
            write_fixture(path)
            source = path / 'corpus.dump'
            def replace_during_restore(dump, expected):
                original = source.read_bytes()
                source.write_bytes(b'x' * len(original))
                return 'a' * 64, True
            with patch.object(HeldFile, 'stat', lambda item: SimpleNamespace(st_size=item.identity[0])), \
                    patch('corpus_verified.check_dump', side_effect=replace_during_restore), self.assertRaises(ValueError):
                verify(path)

    def test_singleton_must_be_unique_and_true(self):
        for value in ('f', r'\N'):
            values = self.values.copy()
            values[0] = value
            with self.subTest(value=value), self.assertRaises(ValueError):
                check_row(self.script(rows=[values]), self.projection)
        with self.assertRaises(ValueError):
            check_row(self.script(columns=self.columns[1:], rows=[self.values[1:]]), self.projection)
        with self.assertRaises(ValueError):
            check_row(self.script(columns=self.columns + ['singleton'], rows=[self.values + ['t']]), self.projection)
        with self.assertRaises(ValueError):
            check_row(self.script(rows=[self.values, self.values]), self.projection)
        with self.assertRaises(ValueError):
            check_row(self.script() + self.script(), self.projection)

    def test_projection_is_bound_as_bytes_at_signing(self):
        digest, plain = check_row(self.script(), self.projection)
        environ = dict(VERIFIED_ROW_SHA256=digest, VERIFIED_RECIPES_PLAIN=str(int(plain)))
        require_verified_projection(self.projection, environ)
        for field, value in [('country', 'us'), ('rel', '20990103_1'), ('schema_version', 7),
                             ('dense', {}), ('chunk', {}), ('lexical', {}), ('retrieval', {})]:
            changed = copy.deepcopy(self.projection)
            if field in changed['recipes']:
                changed['recipes'][field] = value
            else:
                changed[field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                require_verified_projection(changed, environ)
        changed = copy.deepcopy(self.projection)
        changed['recipes']['retrieval']['rrf']['dense_weight'] = 1.0
        with self.assertRaises(ValueError):
            require_verified_projection(changed, environ)
        baseline = copy.deepcopy(self.projection)
        baseline['recipes']['chunk']['zero'] = 0
        values = self.values.copy()
        values[self.columns.index('chunk_recipe')] = json.dumps(baseline['recipes']['chunk'])
        digest, plain = check_row(self.script(rows=[values]), baseline)
        changed = copy.deepcopy(baseline)
        changed['recipes']['chunk']['zero'] = 0.0
        with self.assertRaises(ValueError):
            require_verified_projection(changed, dict(VERIFIED_ROW_SHA256=digest, VERIFIED_RECIPES_PLAIN=str(int(plain))))

    def test_verified_dump_hash_must_match_manifest(self):
        manifest = dict(self.projection, dump={'sha256': 'a' * 64})
        require_verified(manifest, {'VERIFIED_DUMP_SHA256': 'a' * 64})
        for value in ('', 'b' * 64):
            with self.subTest(value=value), self.assertRaises(ValueError):
                require_verified(manifest, {'VERIFIED_DUMP_SHA256': value})

    def test_case_colliding_chunk_keys_are_refused_at_dump_entry(self):
        values = self.values.copy()
        values[self.columns.index('chunk_recipe')] = '{"k":1,"K":2}'
        with self.assertRaises(ValueError):
            check_row(self.script(rows=[values]), None)

    def test_non_go_spelling_never_produces_a_projection_hash(self):
        for column, raw in (('retrieval_recipe', self.values[-1].replace('"dense_weight": 1', '"dense_weight": 1.0')),
                            ('chunk_recipe', '{"version":1,"amount":0.10000000000000001}')):
            values = self.values.copy()
            values[self.columns.index(column)] = raw
            with self.subTest(column=column):
                digest, valid = check_row(self.script(rows=[values]), None)
                self.assertFalse(valid)
                self.assertIsNone(digest)

    def test_non_plain_numbers_cannot_be_signed(self):
        for number in ('1e0', '-0.0'):
            values = self.values.copy()
            values[-1] = values[-1].replace('"dense_weight": 1', '"dense_weight": ' + number)
            _, plain = check_row(self.script(rows=[values]), None)
            self.assertFalse(plain)
            with self.assertRaises(ValueError):
                require_verified_projection(self.projection, dict(VERIFIED_ROW_SHA256='a' * 64,
                                                                  VERIFIED_RECIPES_PLAIN='0'))
