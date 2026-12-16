import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import corpus_dump
import frameworks_dump
from corpus_test_support import recipe_fixture
from frameworks_test_support import release_recipes, release_sql, schema_sql


class IncompleteDumpOutputTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        self.dump = self.path / 'corpus.dump'
        self.dump.write_bytes(b'synthetic archive')
        row, _ = recipe_fixture()
        columns = ('singleton', 'country', 'rel', 'schema_version', 'dense_recipe', 'chunk_recipe',
                   'lexical_recipe', 'retrieval_recipe')
        values = ['t', 'vn', '20990102_1', '6'] + [json.dumps(row[name + '_recipe'])
                  for name in ('dense', 'chunk', 'lexical', 'retrieval')]
        self.law = 'COPY public.release (' + ', '.join(columns) + ') FROM stdin;\n' + '\t'.join(values) + '\n\\.\n'
        self.frameworks = release_sql(2)

    def wrapper(self, data, code=0):
        script = self.path / 'pg_restore'
        script.write_text('#!/usr/bin/env python3\nimport sys\n'
                          'if "--version" in sys.argv:\n print("pg_restore (PostgreSQL) 18.7")\n sys.exit(0)\n'
                          'if "--schema-only" in sys.argv:\n sys.stdout.write(' + repr(schema_sql(2)) + ')\n sys.exit(0)\n'
                          'sys.stdout.write(' + repr(data) + ')\n'
                          'sys.exit(' + str(code) + ')\n')
        script.chmod(0o700)
        return script

    def test_empty_truncated_and_nonzero_outputs_are_refused(self):
        for kind, full in (('law', self.law), ('frameworks', self.frameworks)):
            header, remainder = full.split('\n', 1)
            cases = {'empty': ('', 0), 'mid-row': (header + '\n' + remainder[:10], 0),
                     'missing-terminator': (full.split('\n\\.')[0] + '\n', 0), 'nonzero': (full, 1)}
            for name, (data, code) in cases.items():
                with self.subTest(kind=kind, case=name), patch.dict(os.environ, CORPUS_PG_RESTORE=str(self.wrapper(data, code))):
                    with self.assertRaises(ValueError):
                        if kind == 'law':
                            corpus_dump.check_dump(self.dump, None)
                        else:
                            frameworks_dump.check_dump(self.dump, 2, release_recipes()['retrieval'])

    def test_unterminated_blocks_are_rejected_before_recipe_parsing(self):
        for module, full in ((corpus_dump, self.law), (frameworks_dump, self.frameworks)):
            partial = full.split('\n\\.')[0] + '\n'
            with self.subTest(module=module.__name__), patch.object(module, 'recipe_json') as parsed, self.assertRaises(ValueError):
                if module is corpus_dump:
                    module.check_row(partial, None)
                else:
                    module.check_row(partial, 2, release_recipes()['retrieval'])
            parsed.assert_not_called()
